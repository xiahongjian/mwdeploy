export interface Page<T> {
  items: T[]
  total: number
  page: number
  pageSize: number
}

export interface User {
  id: number
  username: string
  displayName: string
  role: 'admin' | 'operator' | 'viewer'
  status: string
  lastLoginAt?: string
}

export interface LoginResponse {
  token: string
  expiresAt: string
  user: User
}

export interface MeResponse {
  user: User
  permissions: string[]
}

export type HostStatus = 'unknown' | 'reachable' | 'unreachable'

export interface Facts {
  os: { family: string; id: string; versionId: string; prettyName: string }
  kernel: string
  arch: string
  hostname: string
  cpuCores: number
  memTotalMB: number
  diskAvailGB: Record<string, number>
  selinux: string
  swapEnabled: boolean
  ulimits: { nofile: number; nproc: number }
  timezone: string
  timeSynced: boolean
  initSystem: string
  pkgManager: string
  usedPorts: { proto: string; port: number }[]
  partial: boolean
}

export interface Host {
  id: number
  name: string
  hostname?: string
  ip: string
  sshPort: number
  sshUser: string
  credentialId: number
  sudoMode: string
  knownHostsPolicy: string
  status: HostStatus
  labels: Record<string, string>
  facts?: Facts
  lastProbeAt?: string
  lastError?: string
  disabled: boolean
  note?: string
  createdAt: string
}

export interface Credential {
  id: number
  name: string
  type: 'password' | 'ssh_key'
  username: string
  fingerprint?: string
  hasSecret: boolean
  hasSudoPassword: boolean
  createdAt: string
}

export interface ProbeResult {
  status: HostStatus
  facts: Facts
  warnings: string[]
}

export interface RoleVO {
  name: string
  displayName: string
  assign: 'dedicated' | 'colocated'
  min: number
  max: number
  primary: boolean
  alsoRuns: string[]
  requireOdd: boolean
}

export interface PortVO {
  name: string
  port: number
  protocol: string
  scope: string
}

export interface TopologyVO {
  name: string
  displayName: string
  description: string
  nodeMin: number
  nodeMax: number
  roles: RoleVO[]
  ports: PortVO[]
  multiNode: boolean
}

export interface PluginIssue {
  path: string
  message: string
  severity: 'error' | 'warning'
}

export interface PluginVersion {
  version: string
  status: 'loaded' | 'invalid' | 'incompatible' | 'untrusted' | 'removed'
  source: 'dist' | 'custom'
  apiVersion: string
  softwareVersions: string[]
  defaultSoftware: string
  topologies: TopologyVO[]
  issues: PluginIssue[]
  loadedAt: string
}

export interface PluginGroup {
  name: string
  displayName: string
  category: string
  description: string
  icon: string
  latestVersion: string
  versions: PluginVersion[]
}

export interface Cluster {
  id: number
  name: string
  pluginName: string
  pluginVersion: string
  topology: string
  softwareVersion: string
  nodeCount: number
  status: 'draft' | 'deploying' | 'running' | 'failed' | 'partial' | 'stopped'
  lastTaskId: number
  createdAt: string
  updatedAt: string
}

export interface ClusterNode {
  id: number
  hostId: number
  nodeIndex: number
  role: string
  roles: string[]
  status: string
  host?: { name: string; ip: string }
}

export interface ClusterView {
  cluster: Cluster
  nodes: ClusterNode[]
  params: Record<string, unknown>
}

export interface HealthCheckResult {
  id: string
  name: string
  severity: 'critical' | 'warning' | string
  host: string
  hostId: number
  hostName?: string
  nodeIndex: number
  status: 'passed' | 'failed' | 'warning' | 'skipped' | string
  message?: string
  durationMs: number
}

export interface HealthSummary {
  total: number
  passed: number
  failed: number
  warning: number
  skipped: number
}

export interface HealthSnapshot {
  taskId: number
  updatedAt: string
  status: 'passed' | 'failed' | 'warning' | string
  summary: HealthSummary
  checks: HealthCheckResult[]
}

export interface ClusterDetail extends ClusterView {
  lastTask?: Task
  health?: HealthSnapshot
}

export type TaskStatus =
  | 'pending'
  | 'running'
  | 'canceling'
  | 'succeeded'
  | 'partial'
  | 'failed'
  | 'canceled'

export interface BackupChange {
  host: string
  hostId: number
  path: string
  backup: string
}

export interface DirChange {
  host: string
  hostId: number
  path: string
}

export interface ServiceChange {
  host: string
  hostId: number
  name: string
}

export interface FileChange {
  host: string
  hostId: number
  path: string
  sha256: string
}

export interface ContextSnapshot {
  backups: BackupChange[]
  createdDirs: DirChange[]
  startedServices: ServiceChange[]
  renderedFiles: FileChange[]
}

export interface Task {
  id: number
  clusterId: number
  type: 'deploy' | 'verify' | 'retry'
  status: TaskStatus
  phase?: string
  progress: number
  force?: boolean
  errorCode?: string
  errorMessage?: string
  parentTaskId?: number
  operatorId: number
  createdAt: string
  startedAt?: string
  finishedAt?: string
  contextSnapshot?: ContextSnapshot
}

export type StepStatus =
  | 'pending'
  | 'running'
  | 'retrying'
  | 'succeeded'
  | 'failed'
  | 'skipped'
  | 'canceled'

export interface StepExecution {
  id: number
  taskId: number
  phase: string
  stepId: string
  stepName: string
  hostId: number
  nodeIndex: number
  status: StepStatus
  skipReason?: string
  attempt: number
  exitCode?: number
  errorCode?: string
  errorMessage?: string
  startedAt?: string
  finishedAt?: string
  durationMs: number
}

export interface TaskLog {
  id: number
  taskId: number
  stepExecId: number
  hostId: number
  seq: number
  ts: string
  level: string
  stream: string
  line: string
}

export interface PlanSummary {
  clusterId: number
  clusterName: string
  topology: string
  software: string
  nodes: { index: number; hostId: number; name: string; ip: string; role: string; roles: string[] }[]
  phases: { name: string; steps: { stepId: string; name: string; targets: number; order: string }[] }[]
  ports: PortVO[]
}

export interface SystemInfo {
  version: string
  database: string
  executor: string
  pluginsDir: string
  startedAt: string
  uptime: string
}

export interface AuditLog {
  id: number
  actorId: number
  actorName: string
  action: string
  targetType: string
  targetId: string
  detail?: Record<string, unknown>
  ip: string
  requestId: string
  createdAt: string
}

export interface ObservabilitySummary {
  windowDays: number
  total: number
  succeeded: number
  failed: number
  canceled: number
  successRate: number
  byStatus: { status: string; count: number }[]
  slowSteps: {
    id: number
    taskId: number
    phase: string
    stepId: string
    stepName: string
    hostId: number
    status: string
    durationMs: number
    startedAt?: string
  }[]
}
