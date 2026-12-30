// Package store 定义持久化模型与仓储。
package store

import "time"

// User 平台用户。
type User struct {
	ID           uint64     `gorm:"primaryKey" json:"id"`
	Username     string     `gorm:"size:64;uniqueIndex:uk_users_username" json:"username"`
	PasswordHash string     `gorm:"size:255" json:"-"`
	DisplayName  string     `gorm:"size:64" json:"displayName"`
	Role         string     `gorm:"size:16" json:"role"`
	Status       string     `gorm:"size:16;default:active" json:"status"`
	LastLoginAt  *time.Time `json:"lastLoginAt"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

func (User) TableName() string { return "users" }

// Credential 连接凭据，密文永不出库。
type Credential struct {
	ID              uint64    `gorm:"primaryKey" json:"id"`
	Name            string    `gorm:"size:64;uniqueIndex:uk_credentials_name" json:"name"`
	Type            string    `gorm:"size:16" json:"type"`
	Username        string    `gorm:"size:64" json:"username"`
	SecretEnc       []byte    `gorm:"type:blob" json:"-"`
	SudoPasswordEnc []byte    `gorm:"type:blob" json:"-"`
	PassphraseEnc   []byte    `gorm:"type:blob" json:"-"`
	KeyID           string    `gorm:"size:32" json:"keyId"`
	Fingerprint     string    `gorm:"size:128" json:"fingerprint"`
	CreatedBy       uint64    `json:"createdBy"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

func (Credential) TableName() string { return "credentials" }

// Host 目标主机。
type Host struct {
	ID               uint64     `gorm:"primaryKey" json:"id"`
	Name             string     `gorm:"size:64;index:idx_hosts_name" json:"name"`
	Hostname         string     `gorm:"size:128" json:"hostname"`
	IP               string     `gorm:"column:ip;size:45;uniqueIndex:uk_hosts_ip" json:"ip"`
	SSHPort          int        `gorm:"default:22" json:"sshPort"`
	SSHUser          string     `gorm:"size:64;default:root" json:"sshUser"`
	CredentialID     uint64     `gorm:"index:idx_hosts_credential" json:"credentialId"`
	SudoMode         string     `gorm:"size:16;default:nopasswd" json:"sudoMode"`
	KnownHostsPolicy string     `gorm:"size:16;default:tofu" json:"knownHostsPolicy"`
	Labels           string     `gorm:"type:text" json:"-"`
	Status           string     `gorm:"size:16;default:unknown;index:idx_hosts_status" json:"status"`
	FactsJSON        string     `gorm:"type:text" json:"-"`
	LastProbeAt      *time.Time `json:"lastProbeAt"`
	LastError        string     `gorm:"size:512" json:"lastError"`
	Disabled         bool       `gorm:"default:false;index:idx_hosts_disabled" json:"disabled"`
	Note             string     `gorm:"size:255" json:"note"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

func (Host) TableName() string { return "hosts" }

// KnownHost 记录目标机 SSH 主机密钥指纹。
type KnownHost struct {
	ID          uint64    `gorm:"primaryKey" json:"id"`
	HostID      uint64    `gorm:"uniqueIndex:uk_known_hosts" json:"hostId"`
	KeyType     string    `gorm:"size:32;uniqueIndex:uk_known_hosts" json:"keyType"`
	Fingerprint string    `gorm:"size:128" json:"fingerprint"`
	PublicKey   string    `gorm:"type:text" json:"publicKey"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (KnownHost) TableName() string { return "known_hosts" }

// Plugin 已加载的插件版本。
type Plugin struct {
	ID               uint64     `gorm:"primaryKey" json:"id"`
	Name             string     `gorm:"size:64;uniqueIndex:uk_plugins_name_version" json:"name"`
	Version          string     `gorm:"size:32;uniqueIndex:uk_plugins_name_version" json:"version"`
	APIVersion       string     `gorm:"size:32" json:"apiVersion"`
	DisplayName      string     `gorm:"size:128" json:"displayName"`
	Category         string     `gorm:"size:32" json:"category"`
	Path             string     `gorm:"size:512" json:"path"`
	ManifestHash     string     `gorm:"size:64" json:"manifestHash"`
	Status           string     `gorm:"size:16;index:idx_plugins_status" json:"status"`
	ErrorJSON        string     `gorm:"type:text" json:"-"`
	SoftwareVersions string     `gorm:"type:text" json:"-"`
	Topologies       string     `gorm:"type:text" json:"-"`
	LoadedAt         *time.Time `json:"loadedAt"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

func (Plugin) TableName() string { return "plugins" }

// Cluster 部署实例。
type Cluster struct {
	ID              uint64     `gorm:"primaryKey" json:"id"`
	Name            string     `gorm:"size:64;uniqueIndex:uk_clusters_name" json:"name"`
	PluginName      string     `gorm:"size:64;index:idx_clusters_plugin" json:"pluginName"`
	PluginVersion   string     `gorm:"size:32" json:"pluginVersion"`
	Topology        string     `gorm:"size:32" json:"topology"`
	SoftwareVersion string     `gorm:"size:32" json:"softwareVersion"`
	ParamsJSON      string     `gorm:"type:text" json:"-"`
	SecretParamsEnc []byte     `gorm:"type:blob" json:"-"`
	NodeCount       int        `json:"nodeCount"`
	Status          string     `gorm:"size:16;index:idx_clusters_status" json:"status"`
	LastTaskID      uint64     `json:"lastTaskId"`
	HealthJSON      string     `gorm:"type:text" json:"-"`
	HealthAt        *time.Time `json:"-"`
	CreatedBy       uint64     `json:"createdBy"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

func (Cluster) TableName() string { return "clusters" }

// ClusterNode 实例与主机的绑定。
type ClusterNode struct {
	ID        uint64    `gorm:"primaryKey" json:"id"`
	ClusterID uint64    `gorm:"uniqueIndex:uk_cluster_nodes_index;uniqueIndex:uk_cluster_nodes_host" json:"clusterId"`
	HostID    uint64    `gorm:"uniqueIndex:uk_cluster_nodes_host;index:idx_cluster_nodes_host" json:"hostId"`
	NodeIndex int       `gorm:"uniqueIndex:uk_cluster_nodes_index" json:"nodeIndex"`
	Role      string    `gorm:"size:32" json:"role"`
	RolesJSON string    `gorm:"type:text" json:"-"`
	Status    string    `gorm:"size:16;default:pending" json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

func (ClusterNode) TableName() string { return "cluster_nodes" }

// Task 一次执行动作。
type Task struct {
	ID              uint64     `gorm:"primaryKey" json:"id"`
	ClusterID       uint64     `gorm:"index:idx_tasks_cluster" json:"clusterId"`
	Type            string     `gorm:"size:16" json:"type"`
	Status          string     `gorm:"size:16;index:idx_tasks_status" json:"status"`
	Phase           string     `gorm:"size:16" json:"phase"`
	Progress        int        `gorm:"default:0" json:"progress"`
	Force           bool       `gorm:"default:false" json:"force"`
	PlanSnapshot    []byte     `gorm:"type:blob" json:"-"`
	ContextSnapshot []byte     `gorm:"type:blob" json:"-"`
	ParentTaskID    uint64     `json:"parentTaskId"`
	ResumeFromJSON  string     `gorm:"type:text" json:"-"`
	ErrorCode       string     `gorm:"size:64" json:"errorCode"`
	ErrorMessage    string     `gorm:"size:1024" json:"errorMessage"`
	OperatorID      uint64     `json:"operatorId"`
	CreatedAt       time.Time  `json:"createdAt"`
	StartedAt       *time.Time `json:"startedAt"`
	FinishedAt      *time.Time `json:"finishedAt"`
}

func (Task) TableName() string { return "tasks" }

// StepExecution 步骤在某主机上的执行记录。
type StepExecution struct {
	ID           uint64     `gorm:"primaryKey" json:"id"`
	TaskID       uint64     `gorm:"uniqueIndex:uk_step_exec;index:idx_step_exec_task;index:idx_step_exec_status" json:"taskId"`
	Phase        string     `gorm:"size:16;index:idx_step_exec_task" json:"phase"`
	StepID       string     `gorm:"size:64;uniqueIndex:uk_step_exec" json:"stepId"`
	StepName     string     `gorm:"size:128" json:"stepName"`
	HostID       uint64     `gorm:"uniqueIndex:uk_step_exec" json:"hostId"`
	NodeIndex    int        `json:"nodeIndex"`
	Status       string     `gorm:"size:16;index:idx_step_exec_status" json:"status"`
	SkipReason   string     `gorm:"size:32" json:"skipReason"`
	Attempt      int        `gorm:"default:0" json:"attempt"`
	ExitCode     *int       `json:"exitCode"`
	ErrorCode    string     `gorm:"size:64" json:"errorCode"`
	ErrorMessage string     `gorm:"size:1024" json:"errorMessage"`
	StartedAt    *time.Time `json:"startedAt"`
	FinishedAt   *time.Time `json:"finishedAt"`
	DurationMS   int64      `json:"durationMs"`
}

func (StepExecution) TableName() string { return "step_executions" }

// TaskLog 任务日志，按任务内 seq 单调递增。
type TaskLog struct {
	ID         uint64    `gorm:"primaryKey" json:"id"`
	TaskID     uint64    `gorm:"index:idx_task_logs_seq;index:idx_task_logs_host" json:"taskId"`
	StepExecID uint64    `json:"stepExecId"`
	HostID     uint64    `gorm:"index:idx_task_logs_host" json:"hostId"`
	Seq        int64     `gorm:"index:idx_task_logs_seq" json:"seq"`
	TS         time.Time `json:"ts"`
	Level      string    `gorm:"size:8" json:"level"`
	Stream     string    `gorm:"size:8" json:"stream"`
	Line       string    `gorm:"type:text" json:"line"`
}

func (TaskLog) TableName() string { return "task_logs" }

// AuditLog 审计日志。
type AuditLog struct {
	ID         uint64    `gorm:"primaryKey" json:"id"`
	ActorID    uint64    `json:"actorId"`
	ActorName  string    `gorm:"size:64" json:"actorName"`
	Action     string    `gorm:"size:64;index:idx_audit_action" json:"action"`
	TargetType string    `gorm:"size:32" json:"targetType"`
	TargetID   string    `gorm:"size:64" json:"targetId"`
	DetailJSON string    `gorm:"type:text" json:"-"`
	IP         string    `gorm:"size:45" json:"ip"`
	RequestID  string    `gorm:"size:64" json:"requestId"`
	CreatedAt  time.Time `gorm:"index:idx_audit_created" json:"createdAt"`
}

func (AuditLog) TableName() string { return "audit_logs" }

// Setting 运行时设置。
type Setting struct {
	Key       string    `gorm:"size:64;primaryKey" json:"key"`
	Value     string    `gorm:"type:text" json:"value"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (Setting) TableName() string { return "settings" }

// 状态与枚举常量（与 docs/04 保持一致）。
const (
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleViewer   = "viewer"

	UserStatusActive   = "active"
	UserStatusDisabled = "disabled"

	HostStatusUnknown     = "unknown"
	HostStatusReachable   = "reachable"
	HostStatusUnreachable = "unreachable"

	CredentialTypePassword = "password"
	CredentialTypeSSHKey   = "ssh_key"

	PluginStatusLoaded       = "loaded"
	PluginStatusInvalid      = "invalid"
	PluginStatusIncompatible = "incompatible"
	PluginStatusUntrusted    = "untrusted"
	PluginStatusRemoved      = "removed"

	ClusterStatusDraft     = "draft"
	ClusterStatusDeploying = "deploying"
	ClusterStatusRunning   = "running"
	ClusterStatusFailed    = "failed"
	ClusterStatusPartial   = "partial"
	ClusterStatusStopped   = "stopped"

	TaskStatusPending   = "pending"
	TaskStatusRunning   = "running"
	TaskStatusCanceling = "canceling"
	TaskStatusSucceeded = "succeeded"
	TaskStatusPartial   = "partial"
	TaskStatusFailed    = "failed"
	TaskStatusCanceled  = "canceled"

	TaskTypeDeploy = "deploy"
	TaskTypeVerify = "verify"
	TaskTypeRetry  = "retry"

	StepStatusPending   = "pending"
	StepStatusRunning   = "running"
	StepStatusRetrying  = "retrying"
	StepStatusSucceeded = "succeeded"
	StepStatusFailed    = "failed"
	StepStatusSkipped   = "skipped"
	StepStatusCanceled  = "canceled"
)
