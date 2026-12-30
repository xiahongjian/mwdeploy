import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  App as AntdApp,
  Button,
  Card,
  Col,
  Descriptions,
  Popconfirm,
  Row,
  Space,
  Tag,
} from 'antd'
import { useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft, RotateCw, Square, Trash2 } from 'lucide-react'
import dayjs from 'dayjs'
import { api, errorText } from '../api/client'
import type { ClusterDetail, ContextSnapshot, Page, StepExecution, Task, TaskLog } from '../api/types'
import PhaseTimeline, { computePhases } from '../components/PhaseTimeline'
import StepTable from '../components/StepTable'
import LogConsole from '../components/LogConsole'
import StatusBadge from '../components/StatusBadge'
import { brand } from '../theme'

export default function TaskDetail() {
  const { id } = useParams()
  const taskId = Number(id)
  const navigate = useNavigate()
  const { message } = AntdApp.useApp()
  const [task, setTask] = useState<Task | null>(null)
  const [steps, setSteps] = useState<StepExecution[]>([])
  const [cluster, setCluster] = useState<ClusterDetail | null>(null)

  const load = useCallback(async () => {
    try {
      const t = await api.get<Task>(`/tasks/${taskId}`)
      setTask(t.data)
      const s = await api.get<Page<StepExecution>>(`/tasks/${taskId}/steps`)
      setSteps(s.data.items)
      if (t.data.clusterId && !cluster) {
        const c = await api.get<ClusterDetail>(`/clusters/${t.data.clusterId}`)
        setCluster(c.data)
      }
    } catch (err) {
      message.error(errorText(err))
    }
  }, [taskId, cluster, message])

  useEffect(() => {
    if (!Number.isFinite(taskId)) return
    load()
  }, [taskId, load])

  useEffect(() => {
    if (!task) return
    if (task.status !== 'running' && task.status !== 'pending' && task.status !== 'canceling') return
    const timer = setInterval(load, 2000)
    return () => clearInterval(timer)
  }, [task, load])

  const hosts = useMemo(
    () => (cluster?.nodes ?? []).map((n) => ({ id: n.hostId, name: n.host?.name ?? `#${n.hostId}` })),
    [cluster],
  )
  const hostNames = useMemo(() => {
    const map: Record<number, string> = {}
    hosts.forEach((h) => {
      map[h.id] = h.name
    })
    return map
  }, [hosts])

  const phases = useMemo(() => computePhases(steps), [steps])
  const ended = task && ['succeeded', 'failed', 'canceled', 'partial'].includes(task.status)

  const cancel = async () => {
    try {
      await api.post(`/tasks/${taskId}/cancel`)
      message.success('已请求取消')
      load()
    } catch (err) {
      message.error(errorText(err))
    }
  }

  const retry = async () => {
    try {
      const res = await api.post<{ taskId: number }>(`/tasks/${taskId}/retry`, {
        onlyFailedNodes: true,
      })
      message.success('已创建续跑任务')
      navigate(`/tasks/${res.data.taskId}`)
    } catch (err) {
      message.error(errorText(err))
    }
  }

  const remove = async () => {
    try {
      await api.delete(`/tasks/${taskId}`)
      message.success('任务已删除')
      navigate('/tasks')
    } catch (err) {
      message.error(errorText(err))
    }
  }

  if (!task) {
    return <Card size="small">正在加载任务…</Card>
  }

  const duration = task.finishedAt
    ? dayjs(task.finishedAt).diff(dayjs(task.startedAt ?? task.createdAt), 'second')
    : task.startedAt
      ? dayjs().diff(dayjs(task.startedAt), 'second')
      : 0

  return (
    <div className="flex flex-col gap-4">
      <Card size="small" styles={{ body: { padding: 16 } }}>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex items-start gap-3">
            <Button
              type="text"
              size="small"
              icon={<ArrowLeft size={16} />}
              onClick={() => navigate(-1)}
            />
            <div>
              <div className="flex items-center gap-2">
                <span className="text-[16px] font-semibold" style={{ color: brand.text }}>
                  任务 #{task.id}
                </span>
                <StatusBadge status={task.status} size="normal" />
                <Tag bordered={false} style={{ fontSize: 11 }}>
                  {task.type === 'deploy' ? '部署' : task.type === 'verify' ? '健康校验' : '续跑'}
                </Tag>
              </div>
              <div className="mt-1 text-[12px]" style={{ color: brand.textMuted }}>
                {cluster?.cluster.name ? (
                  <a onClick={() => navigate(`/clusters/${cluster.cluster.id}`)}>
                    实例 {cluster.cluster.name}
                  </a>
                ) : (
                  `实例 #${task.clusterId}`
                )}
                {task.phase ? ` · 阶段 ${task.phase}` : ''}
                {duration > 0 ? ` · 耗时 ${duration}s` : ''}
                {task.parentTaskId ? ` · 父任务 #${task.parentTaskId}` : ''}
              </div>
            </div>
          </div>
          <Space>
            {!ended && (
              <Popconfirm title="确认取消该任务？" onConfirm={cancel}>
                <Button danger icon={<Square size={14} />}>
                  取消任务
                </Button>
              </Popconfirm>
            )}
            {ended && task.status !== 'succeeded' && (
              <Button type="primary" icon={<RotateCw size={14} />} onClick={retry}>
                续跑失败节点
              </Button>
            )}
            {ended && (
              <Popconfirm title="删除该任务及其日志？" onConfirm={remove}>
                <Button danger icon={<Trash2 size={14} />}>
                  删除任务
                </Button>
              </Popconfirm>
            )}
          </Space>
        </div>

        {task.errorMessage && (
          <div
            className="mt-3 rounded-md px-3 py-2 text-[12px]"
            style={{ background: '#FEF2F2', border: '1px solid #FECACA', color: '#7F1D1D' }}
          >
            <span className="mono mr-2">{task.errorCode}</span>
            {task.errorMessage}
          </div>
        )}

        <Descriptions
          size="small"
          className="mt-3"
          column={{ xs: 1, sm: 2, md: 4 }}
          items={[
            { key: 'created', label: '创建', children: dayjs(task.createdAt).format('YYYY-MM-DD HH:mm:ss') },
            {
              key: 'started',
              label: '开始',
              children: task.startedAt ? dayjs(task.startedAt).format('MM-DD HH:mm:ss') : '-',
            },
            {
              key: 'finished',
              label: '结束',
              children: task.finishedAt ? dayjs(task.finishedAt).format('MM-DD HH:mm:ss') : '-',
            },
            { key: 'progress', label: '进度', children: `${task.progress}%` },
          ]}
        />
      </Card>

      <Row gutter={[16, 16]}>
        <Col xs={24} xl={6}>
          <Card size="small" title="阶段进度" styles={{ body: { paddingTop: 16 } }}>
            <PhaseTimeline phases={phases} />
          </Card>
        </Col>
        <Col xs={24} xl={18}>
          <Card size="small" title={`步骤执行（${steps.length}）`} styles={{ body: { padding: 0 } }}>
            <StepTable steps={steps} hostNames={hostNames} />
          </Card>
        </Col>
      </Row>

      {task.contextSnapshot && <ContextSnapshotCard snapshot={task.contextSnapshot} />}

      <LogConsole taskId={taskId} hosts={hosts} />
    </div>
  )
}

function ContextSnapshotCard({ snapshot }: { snapshot: ContextSnapshot }) {
  const sectionTitle = (label: string, count: number) => (
    <div className="mb-2 text-[12px] font-medium" style={{ color: brand.text }}>
      {label}
      <span className="ml-1 font-normal" style={{ color: brand.textMuted }}>
        ({count})
      </span>
    </div>
  )
  const empty = (
    <div className="text-[12px]" style={{ color: brand.textMuted }}>
      -
    </div>
  )
  const rowCls = 'border-b py-1.5 last:border-b-0'
  return (
    <Card
      size="small"
      title="失败现场变更清单"
      extra={
        <span className="text-[11px]" style={{ color: brand.textMuted }}>
          失败/取消时目标机上已产生的变更，可用于人工回退
        </span>
      }
    >
      <Row gutter={[16, 16]}>
        <Col xs={24} md={12} xl={6}>
          {sectionTitle('备份文件', snapshot.backups.length)}
          {snapshot.backups.length === 0
            ? empty
            : snapshot.backups.map((b) => (
                <div key={`${b.hostId}-${b.path}-${b.backup}`} className={rowCls} style={{ borderColor: '#F1F5F9' }}>
                  <div className="mono text-[11px]" style={{ color: brand.textMuted }}>
                    {b.host}
                  </div>
                  <div className="mono break-all text-[12px]" style={{ color: brand.text }}>
                    {b.path}
                  </div>
                  <div className="mono break-all text-[11px]" style={{ color: brand.textMuted }}>
                    {b.backup}
                  </div>
                </div>
              ))}
        </Col>
        <Col xs={24} md={12} xl={6}>
          {sectionTitle('已创建目录', snapshot.createdDirs.length)}
          {snapshot.createdDirs.length === 0
            ? empty
            : snapshot.createdDirs.map((d) => (
                <div key={`${d.hostId}-${d.path}`} className={rowCls} style={{ borderColor: '#F1F5F9' }}>
                  <div className="mono text-[11px]" style={{ color: brand.textMuted }}>
                    {d.host}
                  </div>
                  <div className="mono break-all text-[12px]" style={{ color: brand.text }}>
                    {d.path}
                  </div>
                </div>
              ))}
        </Col>
        <Col xs={24} md={12} xl={6}>
          {sectionTitle('已启动/启用服务', snapshot.startedServices.length)}
          {snapshot.startedServices.length === 0
            ? empty
            : snapshot.startedServices.map((s) => (
                <div key={`${s.hostId}-${s.name}`} className={`flex items-center justify-between gap-2 ${rowCls}`} style={{ borderColor: '#F1F5F9' }}>
                  <span className="mono text-[12px]" style={{ color: brand.text }}>
                    {s.name}
                  </span>
                  <span className="mono text-[11px]" style={{ color: brand.textMuted }}>
                    {s.host}
                  </span>
                </div>
              ))}
        </Col>
        <Col xs={24} md={12} xl={6}>
          {sectionTitle('已渲染文件', snapshot.renderedFiles.length)}
          {snapshot.renderedFiles.length === 0
            ? empty
            : snapshot.renderedFiles.map((f) => (
                <div key={`${f.hostId}-${f.path}`} className={rowCls} style={{ borderColor: '#F1F5F9' }}>
                  <div className="mono text-[11px]" style={{ color: brand.textMuted }}>
                    {f.host}
                  </div>
                  <div className="mono break-all text-[12px]" style={{ color: brand.text }}>
                    {f.path}
                  </div>
                  <div className="mono text-[11px]" style={{ color: brand.textMuted }} title={f.sha256}>
                    sha256 {f.sha256.slice(0, 16)}…
                  </div>
                </div>
              ))}
        </Col>
      </Row>
    </Card>
  )
}
