// Package metrics 暴露 Prometheus 指标。
package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry 聚合平台指标。
type Registry struct {
	reg *prometheus.Registry

	TaskCreated   *prometheus.CounterVec
	TaskFinished  *prometheus.CounterVec
	StepDuration  *prometheus.HistogramVec
	SSHActive     prometheus.Gauge
	EventsDropped prometheus.Counter
}

// New 创建指标注册表。
func New() *Registry {
	reg := prometheus.NewRegistry()
	r := &Registry{reg: reg}

	r.TaskCreated = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "mwdeploy_tasks_created_total",
		Help: "创建的任务总数",
	}, []string{"type"})
	r.TaskFinished = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "mwdeploy_tasks_finished_total",
		Help: "结束的任务总数",
	}, []string{"type", "status"})
	r.StepDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "mwdeploy_step_duration_seconds",
		Help:    "步骤执行耗时",
		Buckets: []float64{0.1, 0.5, 1, 5, 15, 30, 60, 180, 600, 1800},
	}, []string{"phase", "status"})
	r.SSHActive = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "mwdeploy_ssh_active_connections",
		Help: "当前活跃 SSH 连接数",
	})
	r.EventsDropped = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "mwdeploy_events_dropped_total",
		Help: "事件总线丢弃的事件数",
	})

	reg.MustRegister(r.TaskCreated, r.TaskFinished, r.StepDuration, r.SSHActive, r.EventsDropped)
	reg.MustRegister(prometheus.NewGoCollector())
	return r
}

// Handler 返回 /metrics 的 HTTP 处理器。
func (r *Registry) Handler() http.Handler {
	return promhttp.HandlerFor(r.reg, promhttp.HandlerOpts{})
}
