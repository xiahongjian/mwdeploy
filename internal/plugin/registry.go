package plugin

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/mwdeploy/mwdeploy/internal/pkg/semver"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// 插件来源。
const (
	// SourceDist 表示来自发布包内、与可执行文件同级的 plugins 目录。
	SourceDist = "dist"
	// SourceCustom 表示来自 plugins.dir 自定义目录，可覆盖随包版本。
	SourceCustom = "custom"
)

// Plugin 是加载后的插件实例。
type Plugin struct {
	Manifest  *Manifest
	Schema    *ParamSchema
	StepFiles map[string]*StepFile
	Status    string
	Source    string
	Issues    []Issue
	LoadedAt  time.Time
}

// Key 返回 name@version。
func (p *Plugin) Key() string {
	return p.Manifest.Metadata.Name + "@" + p.Manifest.Metadata.Version
}

// Name 返回插件名。
func (p *Plugin) Name() string { return p.Manifest.Metadata.Name }

// Version 返回插件版本。
func (p *Plugin) Version() string { return p.Manifest.Metadata.Version }

// Topology 按名称查找拓扑。
func (p *Plugin) Topology(name string) *Topology {
	for i := range p.Manifest.Topologies {
		if p.Manifest.Topologies[i].Name == name {
			return &p.Manifest.Topologies[i]
		}
	}
	return nil
}

// StepFile 返回指定拓扑某阶段的步骤文件。
func (p *Plugin) StepFile(topology, phase string) *StepFile {
	return p.StepFiles[topology+"|"+phase]
}

// DefaultSoftware 返回默认软件版本。
func (p *Plugin) DefaultSoftware() *Software {
	for i := range p.Manifest.Software {
		if p.Manifest.Software[i].Default {
			return &p.Manifest.Software[i]
		}
	}
	if len(p.Manifest.Software) > 0 {
		return &p.Manifest.Software[0]
	}
	return nil
}

// Software 按版本查找软件定义。
func (p *Plugin) Software(version string) *Software {
	for i := range p.Manifest.Software {
		if p.Manifest.Software[i].Version == version {
			return &p.Manifest.Software[i]
		}
	}
	return nil
}

// Options 是注册表构造参数。
type Options struct {
	// Dir 是自定义插件目录，后加载，可覆盖随包的同名同版本插件。
	Dir string
	// DistDir 是发布包内置插件目录（通常为 <exeDir>/plugins），先加载；为空表示不使用。
	DistDir          string
	PlatformVersion  string
	TrustEnabled     bool
	TrustPublicKey   string
	RequireChecksums bool
	Logger           *slog.Logger
}

// Registry 是插件注册表。
type Registry struct {
	mu       sync.RWMutex
	opts     Options
	log      *slog.Logger
	plugins  map[string]*Plugin
	byName   map[string][]*Plugin
	watcher  *fsnotify.Watcher
	onChange func([]*Plugin)
}

// NewRegistry 创建注册表。
func NewRegistry(opts Options) *Registry {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Registry{
		opts:    opts,
		log:     logger,
		plugins: map[string]*Plugin{},
		byName:  map[string][]*Plugin{},
	}
}

// SetOnChange 注册加载完成后的回调（用于持久化）。
func (r *Registry) SetOnChange(fn func([]*Plugin)) { r.onChange = fn }

// LoadAll 全量扫描并加载插件。
//
// 先加载发布包内插件，再加载自定义目录；同 name@version 以后加载的自定义版本为准。
func (r *Registry) LoadAll() ([]*Plugin, error) {
	var loaded []*Plugin

	dist, err := r.scanRoot(r.opts.DistDir, SourceDist)
	if err != nil {
		return nil, err
	}
	loaded = append(loaded, dist...)

	custom, err := r.scanRoot(r.opts.Dir, SourceCustom)
	if err != nil {
		return nil, err
	}
	loaded = append(loaded, custom...)

	sort.Slice(loaded, func(i, j int) bool {
		if loaded[i].Name() != loaded[j].Name() {
			return loaded[i].Name() < loaded[j].Name()
		}
		return compareVersions(loaded[i].Version(), loaded[j].Version()) > 0
	})
	r.swap(loaded)
	// 返回去重后的结果，与注册表内部状态保持一致
	final := r.List()
	if r.onChange != nil {
		r.onChange(final)
	}
	r.log.Info("插件加载完成",
		"total", len(final), "dist", len(dist), "custom", len(custom),
		"dir", r.opts.Dir, "distDir", r.opts.DistDir)
	return final, nil
}

// scanRoot 扫描一个插件根目录下的一级子目录。
// 以 _ 或 . 开头的目录视为内部目录（如 _backup），不会被当作插件。
func (r *Registry) scanRoot(dir, source string) ([]*Plugin, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			r.log.Warn("插件目录不存在", "dir", dir, "source", source)
			return nil, nil
		}
		return nil, fmt.Errorf("读取插件目录 %s 失败: %w", dir, err)
	}

	out := make([]*Plugin, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		root := filepath.Join(dir, name)
		// 没有 manifest.yaml 的目录不是插件（如 schema/、docs/），静默跳过
		if !fileExists(filepath.Join(root, "manifest.yaml")) {
			r.log.Debug("跳过非插件目录", "dir", root, "source", source)
			continue
		}
		out = append(out, r.loadOne(root, source))
	}
	return out, nil
}

func (r *Registry) loadOne(root, source string) *Plugin {
	res, err := ValidateDir(root, r.opts.PlatformVersion)
	if err != nil {
		name := filepath.Base(root)
		return &Plugin{
			Manifest: &Manifest{
				Metadata: Metadata{Name: name, Version: "0.0.0"},
				Root:     root,
			},
			Status:   store.PluginStatusInvalid,
			Source:   source,
			Issues:   []Issue{{Path: "manifest.yaml", Message: err.Error(), Severity: SeverityError}},
			LoadedAt: time.Now().UTC(),
		}
	}

	issues := res.Issues
	if issues == nil {
		// 内存对象也保持「切片非 nil」，避免后续序列化出现 null
		issues = []Issue{}
	}
	status := store.PluginStatusLoaded
	if res.HasErrors() {
		status = store.PluginStatusInvalid
	} else if !res.Compatible {
		status = store.PluginStatusIncompatible
	}

	if r.opts.TrustEnabled {
		checkIssues := VerifyChecksums(root)
		issues = append(issues, checkIssues...)
		fatal := false
		for _, i := range checkIssues {
			if i.Severity == SeverityError {
				fatal = true
			}
		}
		if r.opts.TrustPublicKey != "" {
			if err := VerifySignature(root, r.opts.TrustPublicKey); err != nil {
				issues = append(issues, Issue{Path: "checksums.txt.sig", Message: err.Error(), Severity: SeverityError})
				fatal = true
			}
		}
		if fatal {
			status = store.PluginStatusUntrusted
		}
	}

	return &Plugin{
		Manifest:  res.Manifest,
		Schema:    res.Schema,
		StepFiles: res.StepFiles,
		Status:    status,
		Source:    source,
		Issues:    issues,
		LoadedAt:  time.Now().UTC(),
	}
}

func (r *Registry) swap(list []*Plugin) {
	r.mu.Lock()
	defer r.mu.Unlock()
	plugins := make(map[string]*Plugin, len(list))
	order := make([]string, 0, len(list))
	for _, p := range list {
		key := p.Key()
		if _, exists := plugins[key]; !exists {
			order = append(order, key)
		}
		// 后加载的覆盖先加载的：外部目录优先于内置目录
		plugins[key] = p
	}
	byName := map[string][]*Plugin{}
	for _, key := range order {
		p := plugins[key]
		byName[p.Name()] = append(byName[p.Name()], p)
	}
	r.plugins = plugins
	r.byName = byName
}

// List 返回全部已加载插件。
func (r *Registry) List() []*Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Plugin, 0, len(r.plugins))
	for _, p := range r.plugins {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name() != out[j].Name() {
			return out[i].Name() < out[j].Name()
		}
		return compareVersions(out[i].Version(), out[j].Version()) > 0
	})
	return out
}

// ByName 返回某插件的所有版本（按版本降序）。
func (r *Registry) ByName(name string) []*Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	list := r.byName[name]
	out := make([]*Plugin, len(list))
	copy(out, list)
	sort.Slice(out, func(i, j int) bool {
		return compareVersions(out[i].Version(), out[j].Version()) > 0
	})
	return out
}

// Get 按名称与版本查找；版本为空时取最新。
func (r *Registry) Get(name, version string) (*Plugin, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if version != "" {
		p, ok := r.plugins[name+"@"+version]
		return p, ok
	}
	list := r.byName[name]
	if len(list) == 0 {
		return nil, false
	}
	best := list[0]
	for _, p := range list[1:] {
		if compareVersions(p.Version(), best.Version()) > 0 {
			best = p
		}
	}
	return best, true
}

// GetLoaded 返回可用（loaded）的插件。
func (r *Registry) GetLoaded(name, version string) (*Plugin, error) {
	p, ok := r.Get(name, version)
	if !ok {
		return nil, fmt.Errorf("插件 %s@%s 不存在", name, version)
	}
	if p.Status != store.PluginStatusLoaded {
		return nil, fmt.Errorf("插件 %s 当前状态为 %s，不可用于部署", p.Key(), p.Status)
	}
	return p, nil
}

// StartWatch 启动目录监听，实现热加载。
func (r *Registry) StartWatch(ctx context.Context) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("创建文件监听失败: %w", err)
	}
	r.watcher = w
	r.addWatches()

	go func() {
		var timer *time.Timer
		trigger := func() {
			if timer != nil {
				timer.Stop()
			}
			timer = time.AfterFunc(500*time.Millisecond, func() {
				if _, err := r.LoadAll(); err != nil {
					r.log.Error("插件热加载失败", "error", err)
				}
				r.addWatches()
			})
		}
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-w.Events:
				if !ok {
					return
				}
				trigger()
			case err, ok := <-w.Errors:
				if !ok {
					return
				}
				r.log.Warn("插件目录监听异常", "error", err)
			}
		}
	}()
	return nil
}

func (r *Registry) addWatches() {
	if r.watcher == nil {
		return
	}
	_ = r.watcher.Add(r.opts.Dir)
	entries, err := os.ReadDir(r.opts.Dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			_ = r.watcher.Add(filepath.Join(r.opts.Dir, e.Name()))
		}
	}
}

// Close 停止监听。
func (r *Registry) Close() error {
	if r.watcher != nil {
		return r.watcher.Close()
	}
	return nil
}

func compareVersions(a, b string) int {
	va, errA := semver.Parse(a)
	vb, errB := semver.Parse(b)
	if errA != nil || errB != nil {
		return strings.Compare(a, b)
	}
	return semver.Compare(va, vb)
}
