package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
)

// ContextSnapshot 是任务失败/取消时落库的“变更清单”，记录本次任务在各主机上已经产生的变更。
// 用途：UI 展示已产生的变更、人工回退依据、诊断导出；也是后续 reserved.rollback 的数据基础。
type ContextSnapshot struct {
	Backups         []BackupChange  `json:"backups"`
	CreatedDirs     []DirChange     `json:"createdDirs"`
	StartedServices []ServiceChange `json:"startedServices"`
	RenderedFiles   []FileChange    `json:"renderedFiles"`
}

// BackupChange 是模板覆盖文件前生成的备份。
type BackupChange struct {
	Host   string `json:"host"`
	HostID uint64 `json:"hostId"`
	Path   string `json:"path"`
	Backup string `json:"backup"`
}

// DirChange 是平台创建/确保存在的目录。
type DirChange struct {
	Host   string `json:"host"`
	HostID uint64 `json:"hostId"`
	Path   string `json:"path"`
}

// ServiceChange 是已启动/重启的 systemd 服务。
type ServiceChange struct {
	Host   string `json:"host"`
	HostID uint64 `json:"hostId"`
	Name   string `json:"name"`
}

// FileChange 是已渲染写入的文件及其摘要。
type FileChange struct {
	Host   string `json:"host"`
	HostID uint64 `json:"hostId"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// Empty 判断快照是否没有任何变更。
func (s *ContextSnapshot) Empty() bool {
	return len(s.Backups) == 0 && len(s.CreatedDirs) == 0 &&
		len(s.StartedServices) == 0 && len(s.RenderedFiles) == 0
}

// Total 返回变更条目总数。
func (s *ContextSnapshot) Total() int {
	return len(s.Backups) + len(s.CreatedDirs) + len(s.StartedServices) + len(s.RenderedFiles)
}

// ParseContextSnapshot 解析任务落库的失败快照；为空或损坏时返回 nil。
func ParseContextSnapshot(raw []byte) *ContextSnapshot {
	if len(raw) == 0 {
		return nil
	}
	var snap ContextSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil
	}
	return &snap
}

// ChangeRecorder 并发安全地收集一次任务执行过程中的变更。
// 同一条变更只记录一次；动作在多种主机上执行时按 host 区分。
type ChangeRecorder struct {
	mu      sync.Mutex
	seen    map[string]bool
	fileIdx map[string]int
	snap    ContextSnapshot
}

// NewChangeRecorder 创建变更收集器。
func NewChangeRecorder() *ChangeRecorder {
	return &ChangeRecorder{seen: map[string]bool{}, fileIdx: map[string]int{}}
}

func (c *ChangeRecorder) add(key string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen[key] {
		return false
	}
	c.seen[key] = true
	return true
}

// RecordBackup 记录模板覆盖前的备份文件。
func (c *ChangeRecorder) RecordBackup(host string, hostID uint64, path, backup string) {
	key := fmt.Sprintf("backup|%d|%s|%s", hostID, path, backup)
	if !c.add(key) {
		return
	}
	c.mu.Lock()
	c.snap.Backups = append(c.snap.Backups, BackupChange{Host: host, HostID: hostID, Path: path, Backup: backup})
	c.mu.Unlock()
}

// RecordDir 记录新建/确保存在的目录。
func (c *ChangeRecorder) RecordDir(host string, hostID uint64, path string) {
	key := fmt.Sprintf("dir|%d|%s", hostID, path)
	if !c.add(key) {
		return
	}
	c.mu.Lock()
	c.snap.CreatedDirs = append(c.snap.CreatedDirs, DirChange{Host: host, HostID: hostID, Path: path})
	c.mu.Unlock()
}

// RecordService 记录已启动/重启的服务。
func (c *ChangeRecorder) RecordService(host string, hostID uint64, name string) {
	key := fmt.Sprintf("svc|%d|%s", hostID, name)
	if !c.add(key) {
		return
	}
	c.mu.Lock()
	c.snap.StartedServices = append(c.snap.StartedServices, ServiceChange{Host: host, HostID: hostID, Name: name})
	c.mu.Unlock()
}

// RecordFile 记录已渲染写入的文件；同一主机同一路径重复渲染时更新摘要并保留最后状态。
func (c *ChangeRecorder) RecordFile(host string, hostID uint64, path, sum string) {
	if c == nil {
		return
	}
	key := fmt.Sprintf("%d|%s", hostID, path)
	c.mu.Lock()
	defer c.mu.Unlock()
	if idx, ok := c.fileIdx[key]; ok {
		c.snap.RenderedFiles[idx].SHA256 = sum
		return
	}
	c.fileIdx[key] = len(c.snap.RenderedFiles)
	c.snap.RenderedFiles = append(c.snap.RenderedFiles, FileChange{Host: host, HostID: hostID, Path: path, SHA256: sum})
}

// Snapshot 返回按主机与路径排序后的快照副本。
func (c *ChangeRecorder) Snapshot() ContextSnapshot {
	out := ContextSnapshot{
		Backups:         []BackupChange{},
		CreatedDirs:     []DirChange{},
		StartedServices: []ServiceChange{},
		RenderedFiles:   []FileChange{},
	}
	if c == nil {
		return out
	}
	c.mu.Lock()
	out.Backups = append(out.Backups, c.snap.Backups...)
	out.CreatedDirs = append(out.CreatedDirs, c.snap.CreatedDirs...)
	out.StartedServices = append(out.StartedServices, c.snap.StartedServices...)
	out.RenderedFiles = append(out.RenderedFiles, c.snap.RenderedFiles...)
	c.mu.Unlock()
	sort.SliceStable(out.Backups, func(i, j int) bool {
		if out.Backups[i].HostID != out.Backups[j].HostID {
			return out.Backups[i].HostID < out.Backups[j].HostID
		}
		if out.Backups[i].Path != out.Backups[j].Path {
			return out.Backups[i].Path < out.Backups[j].Path
		}
		return out.Backups[i].Backup < out.Backups[j].Backup
	})
	sort.SliceStable(out.CreatedDirs, func(i, j int) bool {
		if out.CreatedDirs[i].HostID != out.CreatedDirs[j].HostID {
			return out.CreatedDirs[i].HostID < out.CreatedDirs[j].HostID
		}
		return out.CreatedDirs[i].Path < out.CreatedDirs[j].Path
	})
	sort.SliceStable(out.StartedServices, func(i, j int) bool {
		if out.StartedServices[i].HostID != out.StartedServices[j].HostID {
			return out.StartedServices[i].HostID < out.StartedServices[j].HostID
		}
		return out.StartedServices[i].Name < out.StartedServices[j].Name
	})
	sort.SliceStable(out.RenderedFiles, func(i, j int) bool {
		if out.RenderedFiles[i].HostID != out.RenderedFiles[j].HostID {
			return out.RenderedFiles[i].HostID < out.RenderedFiles[j].HostID
		}
		return out.RenderedFiles[i].Path < out.RenderedFiles[j].Path
	})
	return out
}

// Empty 判断是否没有任何变更。
func (c *ChangeRecorder) Empty() bool {
	if c == nil {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap.Empty()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
