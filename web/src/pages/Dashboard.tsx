import { useEffect, useState } from 'react'
import { Alert, Button, Card, Col, Row, Table, Tag } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useNavigate } from 'react-router-dom'
import { Activity, AlertTriangle, Database, Server } from 'lucide-react'
import dayjs from 'dayjs'
import { api, errorText } from '../api/client'
import type { Cluster, Host, Page, PluginGroup, Task } from '../api/types'
import StatusBadge from '../components/StatusBadge'
import EmptyState from '../components/EmptyState'
import ObservabilityPanel from './ObservabilityPanel'
import { brand } from '../theme'

interface Kpi {
  key: string
  label: string
  value: number
  hint: string
  color: string
  icon: JSX.Element
  to: string
}

export default function Dashboard() {
  const navigate = useNavigate()
  const [loading, setLoading] = useState(true)
  const [kpis, setKpis] = useState<Kpi[]>([])
  const [running, setRunning] = useState<Task[]>([])
  const [failed, setFailed] = useState<Task[]>([])
  const [pluginAlert, setPluginAlert] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    const load = async () => {
      try {
        const [clusters, failedClustersRes, runningRes, failedRes, hosts, plugins] = await Promise.all([
          api.get<Page<Cluster>>('/clusters', { params: { pageSize: 1 } }),
          api.get<Page<Cluster>>('/clusters', { params: { status: 'failed', pageSize: 1 } }),
          api.get<Page<Task>>('/tasks', { params: { status: 'running', pageSize: 5 } }),
          api.get<Page<Task>>('/tasks', { params: { status: 'failed', pageSize: 5 } }),
          api.get<Page<Host>>('/hosts', { params: { status: 'reachable', pageSize: 1 } }),
          api.get<Page<PluginGroup>>('/plugins'),
        ])
        if (!alive) return
        setRunning(runningRes.data.items)
        setFailed(failedRes.data.items)
        const bad = plugins.data.items.filter((p) =>
          p.versions.some((v) => v.status === 'invalid' || v.status === 'incompatible'),
        )
        setPluginAlert(
          bad.length > 0 ? `有 ${bad.length} 个插件不可用：${bad.map((b) => b.displayName).join('、')}` : null,
        )
        setKpis([
          {
            key: 'clusters',
            label: '部署实例',
            value: clusters.data.total,
            hint: '全部中间件实例',
            color: brand.primary,
            icon: <Database size={18} />,
            to: '/clusters',
          },
          {
            key: 'running',
            label: '运行中任务',
            value: runningRes.data.total,
            hint: '正在执行或等待执行',
            color: brand.info,
            icon: <Activity size={18} />,
            to: '/tasks',
          },
          {
            key: 'failed',
            label: '失败实例',
            value: failedClustersRes.data.total,
            hint: '需要人工处理',
            color: brand.danger,
            icon: <AlertTriangle size={18} />,
            to: '/clusters?status=failed',
          },
          {
            key: 'hosts',
            label: '在线主机',
            value: hosts.data.total,
            hint: '最近探测可达',
            color: brand.success,
            icon: <Server size={18} />,
            to: '/hosts',
          },
        ])
      } catch (err) {
        // 概览属于只读页面，失败时保持空态
        console.error(errorText(err))
      } finally {
        if (alive) setLoading(false)
      }
    }
    load()
    const timer = setInterval(load, 15000)
    return () => {
      alive = false
      clearInterval(timer)
    }
  }, [])

  const runningColumns: ColumnsType<Task> = [
    {
      title: '任务',
      dataIndex: 'id',
      width: 72,
      render: (id: number) => <span className="mono text-[12px]">#{id}</span>,
    },
    { title: '类型', dataIndex: 'type', width: 90, render: (t: string) => typeText(t) },
    {
      title: '阶段',
      dataIndex: 'phase',
      width: 100,
      render: (p?: string) => (p ? <Tag bordered={false} style={{ fontSize: 11 }}>{p}</Tag> : '-'),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 100,
      render: (s: string) => <StatusBadge status={s} size="small" />,
    },
    {
      title: '开始时间',
      dataIndex: 'createdAt',
      render: (v: string) => (
        <span className="text-[12px]" style={{ color: brand.textMuted }}>
          {dayjs(v).format('MM-DD HH:mm:ss')}
        </span>
      ),
    },
    {
      title: '',
      width: 64,
      render: (_, row) => (
        <Button size="small" type="link" onClick={() => navigate(`/tasks/${row.id}`)}>
          查看
        </Button>
      ),
    },
  ]

  const failedColumns: ColumnsType<Task> = [
    {
      title: '任务',
      dataIndex: 'id',
      width: 72,
      render: (id: number) => <span className="mono text-[12px]">#{id}</span>,
    },
    {
      title: '阶段',
      dataIndex: 'phase',
      width: 90,
      render: (p?: string) => (
        <span className="text-[11px]" style={{ color: brand.textMuted }}>
          {p ?? '-'}
        </span>
      ),
    },
    {
      title: '错误',
      dataIndex: 'errorMessage',
      ellipsis: true,
      render: (m?: string) => (
        <span className="text-[12px]" title={m} style={{ color: brand.danger }}>
          {m ?? '-'}
        </span>
      ),
    },
  ]

  return (
    <div className="flex flex-col gap-4">
      {pluginAlert && (
        <Alert
          type="warning"
          showIcon
          message={pluginAlert}
          action={
            <Button size="small" type="link" onClick={() => navigate('/plugins')}>
              查看原因
            </Button>
          }
        />
      )}

      <Row gutter={[16, 16]}>
        {kpis.map((k) => (
          <Col xs={24} sm={12} xl={6} key={k.key}>
            <div
              className="panel cursor-pointer p-4 transition-all hover:-translate-y-0.5 hover:shadow-sm"
              onClick={() => navigate(k.to)}
            >
              <div className="flex items-start justify-between">
                <div>
                  <div className="text-[12px] font-medium" style={{ color: brand.textMuted }}>
                    {k.label}
                  </div>
                  <div className="kpi-value mt-2 text-[28px] leading-none" style={{ color: brand.text }}>
                    {loading ? '—' : k.value}
                  </div>
                  <div className="mt-2 text-[11px]" style={{ color: '#94A3B8' }}>
                    {k.hint}
                  </div>
                </div>
                <div
                  className="flex h-9 w-9 items-center justify-center rounded-lg"
                  style={{ background: `${k.color}14`, color: k.color }}
                >
                  {k.icon}
                </div>
              </div>
            </div>
          </Col>
        ))}
      </Row>

      <ObservabilityPanel />

      <Row gutter={[16, 16]} align="stretch">
        <Col xs={24} xl={14}>
          <Card
            size="small"
            title={<span className="text-[13px] font-medium">进行中任务</span>}
            extra={
              <Button size="small" type="link" onClick={() => navigate('/tasks')}>
                全部任务
              </Button>
            }
            styles={{ body: { padding: 0 } }}
            style={{ height: '100%' }}
          >
            <Table<Task>
              rowKey="id"
              size="small"
              loading={loading}
              columns={runningColumns}
              dataSource={running}
              pagination={false}
              scroll={{ x: 560 }}
              locale={{
                emptyText: (
                  <EmptyState
                    compact
                    title="当前没有运行中的任务"
                    description="从中间件目录选择一种中间件，按向导创建部署实例后即可在此看到执行进度。"
                    action={
                      <Button type="primary" onClick={() => navigate('/catalog')}>
                        去创建部署
                      </Button>
                    }
                  />
                ),
              }}
              onRow={(row) => ({ onClick: () => navigate(`/tasks/${row.id}`), style: { cursor: 'pointer' } })}
            />
          </Card>
        </Col>
        <Col xs={24} xl={10}>
          <Card
            size="small"
            title={<span className="text-[13px] font-medium">最近失败</span>}
            styles={{ body: { padding: 0 } }}
            style={{ height: '100%' }}
          >
            <Table<Task>
              rowKey="id"
              size="small"
              loading={loading}
              columns={failedColumns}
              dataSource={failed}
              pagination={false}
              scroll={{ x: 360 }}
              locale={{
                emptyText: (
                  <EmptyState compact title="最近没有失败任务" description="任务失败后会出现在这里，并保留完整的步骤与日志。" />
                ),
              }}
              onRow={(row) => ({ onClick: () => navigate(`/tasks/${row.id}`), style: { cursor: 'pointer' } })}
            />
          </Card>
        </Col>
      </Row>
    </div>
  )
}

function typeText(t: string) {
  switch (t) {
    case 'deploy':
      return '部署'
    case 'verify':
      return '健康校验'
    case 'retry':
      return '续跑'
    default:
      return t
  }
}
