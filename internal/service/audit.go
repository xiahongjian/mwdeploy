package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/store"
)

// AuditService 提供审计日志查询与写入。
type AuditService struct {
	store *store.Store
}

// NewAuditService 创建审计服务。
func NewAuditService(st *store.Store) *AuditService {
	return &AuditService{store: st}
}

// AuditVO 是审计日志的展示对象，detail 以对象形式返回便于前端渲染。
type AuditVO struct {
	ID         uint64         `json:"id"`
	ActorID    uint64         `json:"actorId"`
	ActorName  string         `json:"actorName"`
	Action     string         `json:"action"`
	TargetType string         `json:"targetType"`
	TargetID   string         `json:"targetId"`
	Detail     map[string]any `json:"detail,omitempty"`
	IP         string         `json:"ip"`
	RequestID  string         `json:"requestId"`
	CreatedAt  time.Time      `json:"createdAt"`
}

// AuditQuery 与 store.AuditQuery 对齐。
type AuditQuery struct {
	Action    string
	ActorName string
	From      *time.Time
	To        *time.Time
	Page      int
	PageSize  int
}

// Record 写入一条审计日志（失败仅由调用方决定是否忽略，不阻塞主流程）。
func (s *AuditService) Record(ctx context.Context, a *store.AuditLog) error {
	return s.store.Audits.Create(ctx, a)
}

// List 分页查询审计日志。
func (s *AuditService) List(ctx context.Context, q AuditQuery) ([]AuditVO, int64, error) {
	items, total, err := s.store.Audits.List(ctx, store.AuditQuery{
		Action: q.Action, ActorName: q.ActorName, From: q.From, To: q.To,
		Page: q.Page, PageSize: q.PageSize,
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]AuditVO, 0, len(items))
	for _, it := range items {
		vo := AuditVO{
			ID: it.ID, ActorID: it.ActorID, ActorName: it.ActorName,
			Action: it.Action, TargetType: it.TargetType, TargetID: it.TargetID,
			IP: it.IP, RequestID: it.RequestID, CreatedAt: it.CreatedAt,
		}
		if it.DetailJSON != "" {
			var m map[string]any
			if json.Unmarshal([]byte(it.DetailJSON), &m) == nil {
				vo.Detail = m
			}
		}
		out = append(out, vo)
	}
	return out, total, nil
}

// Actions 返回已记录的审计动作去重列表。
func (s *AuditService) Actions(ctx context.Context) ([]string, error) {
	return s.store.Audits.Actions(ctx)
}
