// Package ws 提供任务事件总线与 WebSocket 推送。
package ws

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/engine"
	"github.com/mwdeploy/mwdeploy/internal/metrics"
	"github.com/mwdeploy/mwdeploy/internal/pkg/redact"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// Frame 是推送给客户端的事件帧。
type Frame struct {
	V      int       `json:"v"`
	Type   string    `json:"type"`
	Seq    int64     `json:"seq"`
	TaskID uint64    `json:"taskId"`
	TS     time.Time `json:"ts"`
	Data   any       `json:"data"`
}

type subscriber struct {
	id int
	ch chan Frame
}

// Topic 是单个任务的订阅集合与回放缓冲。
type Topic struct {
	mu     sync.Mutex
	subs   []subscriber
	ring   []Frame
	nextID int
	last   int64
}

const (
	ringSize       = 2000
	subBuffer      = 1024
	logBatchSize   = 64
	logFlushPeriod = 200 * time.Millisecond
)

// Bus 既实现了 engine.Sink，也承担事件分发与日志落库。
type Bus struct {
	store   *store.Store
	metrics *metrics.Registry
	log     *slog.Logger

	mu     sync.RWMutex
	topics map[uint64]*Topic

	logCh   chan store.TaskLog
	seqMu   sync.Mutex
	seqs    map[uint64]int64
	dropped int64
}

// NewBus 创建事件总线。
func NewBus(st *store.Store, m *metrics.Registry, logger *slog.Logger) *Bus {
	if logger == nil {
		logger = slog.Default()
	}
	b := &Bus{
		store:   st,
		metrics: m,
		log:     logger,
		topics:  map[uint64]*Topic{},
		logCh:   make(chan store.TaskLog, 4096),
		seqs:    map[uint64]int64{},
	}
	go b.flushLoop()
	return b
}

// Subscribe 订阅指定任务的事件流。
func (b *Bus) Subscribe(taskID uint64) (<-chan Frame, func()) {
	t := b.topic(taskID)
	ch := make(chan Frame, subBuffer)
	t.mu.Lock()
	t.nextID++
	sub := subscriber{id: t.nextID, ch: ch}
	t.subs = append(t.subs, sub)
	// 回放最近事件
	ringCopy := make([]Frame, len(t.ring))
	copy(ringCopy, t.ring)
	t.mu.Unlock()

	go func() {
		for _, f := range ringCopy {
			select {
			case ch <- f:
			default:
			}
		}
	}()

	cancel := func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		for i, s := range t.subs {
			if s.id == sub.id {
				t.subs = append(t.subs[:i], t.subs[i+1:]...)
				close(ch)
				return
			}
		}
	}
	return ch, cancel
}

// Publish 向任务的所有订阅者推送事件。
func (b *Bus) Publish(taskID uint64, typ string, data any) {
	t := b.topic(taskID)
	t.mu.Lock()
	t.last++
	frame := Frame{V: 1, Type: typ, Seq: t.last, TaskID: taskID, TS: time.Now().UTC(), Data: data}
	t.ring = append(t.ring, frame)
	if len(t.ring) > ringSize {
		t.ring = t.ring[len(t.ring)-ringSize:]
	}
	subs := make([]subscriber, len(t.subs))
	copy(subs, t.subs)
	t.mu.Unlock()

	for _, s := range subs {
		select {
		case s.ch <- frame:
		default:
			b.countDropped()
		}
	}
}

func (b *Bus) topic(taskID uint64) *Topic {
	b.mu.RLock()
	t, ok := b.topics[taskID]
	b.mu.RUnlock()
	if ok {
		return t
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if t, ok := b.topics[taskID]; ok {
		return t
	}
	t = &Topic{}
	b.topics[taskID] = t
	return t
}

func (b *Bus) countDropped() {
	b.mu.Lock()
	b.dropped++
	b.mu.Unlock()
	if b.metrics != nil {
		b.metrics.EventsDropped.Inc()
	}
}

// TaskChanged 实现 engine.Sink。
func (b *Bus) TaskChanged(ctx context.Context, task *store.Task) {
	b.Publish(task.ID, "task.status", map[string]any{
		"status":       task.Status,
		"phase":        task.Phase,
		"progress":     task.Progress,
		"errorCode":    task.ErrorCode,
		"errorMessage": task.ErrorMessage,
	})
	if task.Status == store.TaskStatusSucceeded || task.Status == store.TaskStatusFailed ||
		task.Status == store.TaskStatusCanceled || task.Status == store.TaskStatusPartial {
		if b.metrics != nil {
			b.metrics.TaskFinished.WithLabelValues(task.Type, task.Status).Inc()
		}
		// 终态时同步实例状态，便于列表页直接展示
		clusterStatus := store.ClusterStatusFailed
		if task.Status == store.TaskStatusSucceeded {
			clusterStatus = store.ClusterStatusRunning
		}
		ctxBg, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := b.store.Clusters.UpdateStatus(ctxBg, task.ClusterID, clusterStatus); err != nil {
			b.log.Warn("更新实例状态失败", "clusterId", task.ClusterID, "error", err)
		}
	}
}

// PhaseChanged 实现 engine.Sink。
func (b *Bus) PhaseChanged(ctx context.Context, taskID uint64, phase, status string, stats engine.HostStats) {
	b.Publish(taskID, "phase.status", map[string]any{
		"phase":  phase,
		"status": status,
		"hostStats": map[string]any{
			"ok":   stats.OK,
			"fail": stats.Fail,
			"skip": stats.Skip,
		},
	})
}

// StepChanged 实现 engine.Sink。
func (b *Bus) StepChanged(ctx context.Context, step *store.StepExecution) {
	data := map[string]any{
		"stepExecId": step.ID,
		"stepId":     step.StepID,
		"stepName":   step.StepName,
		"phase":      step.Phase,
		"hostId":     step.HostID,
		"nodeIndex":  step.NodeIndex,
		"status":     step.Status,
		"attempt":    step.Attempt,
		"durationMs": step.DurationMS,
	}
	if step.ExitCode != nil {
		data["exitCode"] = *step.ExitCode
	}
	if step.SkipReason != "" {
		data["skipReason"] = step.SkipReason
	}
	if step.ErrorMessage != "" {
		data["errorMessage"] = step.ErrorMessage
	}
	if b.metrics != nil {
		// 终态且有实际耗时时记录步骤耗时直方图（running 等中间态不重复计入）
		switch step.Status {
		case store.StepStatusSucceeded, store.StepStatusFailed, store.StepStatusSkipped, store.StepStatusCanceled:
			if step.DurationMS > 0 {
				b.metrics.StepDuration.WithLabelValues(step.Phase, step.Status).
					Observe(float64(step.DurationMS) / 1000.0)
			}
		}
	}
	b.Publish(step.TaskID, "step.status", data)
}

// Log 实现 engine.Sink：先落库（批量），再推送。
func (b *Bus) Log(ctx context.Context, entry engine.LogEntry) {
	line := redact.Line(entry.Line, 8192)
	seq := b.nextSeq(entry.TaskID)
	rec := store.TaskLog{
		TaskID:     entry.TaskID,
		StepExecID: entry.StepExecID,
		HostID:     entry.HostID,
		Seq:        seq,
		TS:         entry.TS,
		Level:      entry.Level,
		Stream:     entry.Stream,
		Line:       line,
	}
	select {
	case b.logCh <- rec:
	default:
		b.countDropped()
	}
	b.Publish(entry.TaskID, "log", map[string]any{
		"seq":        seq,
		"stepExecId": entry.StepExecID,
		"hostId":     entry.HostID,
		"level":      entry.Level,
		"stream":     entry.Stream,
		"line":       line,
	})
}

func (b *Bus) nextSeq(taskID uint64) int64 {
	b.seqMu.Lock()
	defer b.seqMu.Unlock()
	b.seqs[taskID]++
	return b.seqs[taskID]
}

// InitSeq 在续跑时把起始序号对齐到已有最大值。
func (b *Bus) InitSeq(taskID uint64, seq int64) {
	b.seqMu.Lock()
	defer b.seqMu.Unlock()
	if b.seqs[taskID] < seq {
		b.seqs[taskID] = seq
	}
}

func (b *Bus) flushLoop() {
	ticker := time.NewTicker(logFlushPeriod)
	defer ticker.Stop()
	batch := make([]store.TaskLog, 0, logBatchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		rows := make([]store.TaskLog, len(batch))
		copy(rows, batch)
		batch = batch[:0]
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := b.store.Tasks.AppendLogs(ctx, rows); err != nil {
			b.log.Error("写入任务日志失败", "error", err)
		}
	}
	for {
		select {
		case rec := <-b.logCh:
			batch = append(batch, rec)
			if len(batch) >= logBatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

// Dropped 返回被丢弃的事件数。
func (b *Bus) Dropped() int64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.dropped
}
