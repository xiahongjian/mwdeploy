import { useCallback, useEffect, useState } from 'react'
import {
  App as AntdApp,
  Button,
  Card,
  Col,
  Descriptions,
  Popconfirm,
  Row,
  Space,
  Table,
  Tag,
} from 'antd'
import { useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft, Pencil, Play, RefreshCw, Trash2 } from 'lucide-react'
import dayjs from 'dayjs'
import { api, errorText } from '../api/client'
import type { ClusterDetail as ClusterDetailType, HealthCheckResult, Page, Task } from '../api/types'
import StatusBadge from '../components/StatusBadge'
import EmptyState from '../components/EmptyState'
import { brand } from '../theme'

export default function ClusterDetail() {
  const { id } = useParams()
  const clusterId = Number(id)
  const navigate = useNavigate()
  const { message } = AntdApp.useApp()
  const [data, setData] = useState<ClusterDetailType | null>(null)
  const [tasks, setTasks] = useState<Task[]>([])
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      const res = await api.get<ClusterDetailType>(`/clusters/${clusterId}`)
      setData(res.data)
      const t = await api.get<Page<Task>>('/tasks', {
        params: { clusterId, pageSize: 10 },
      })
      setTasks(t.data.items)
    } catch (err) {
      message.error(errorText(err))
    }
  }, [clusterId, message])

  useEffect(() => {
    if (!Number.isFinite(clusterId)) return
    load()
  }, [clusterId, load])

  useEffect(() => {
    if (!data) return
    if (data.cluster.status !== 'deploying') return
    const timer = setInterval(load, 3000)
    return () => clearInterval(timer)
  }, [data, load])

  const deploy = async (type: 'deploy' | 'verify', force = false) => {
    setBusy(true)
    try {
      const res = await api.post<{ taskId: number }>(`/clusters/${clusterId}/tasks`, { type, force })
      message.success('任务已创建')
      navigate(`/tasks/${res.data.taskId}`)
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  const remove = async () => {
    try {
      await api.delete(`/clusters/${clusterId}`)
      message.success('实例已删除')
      navigate('/clusters')
    } catch (err) {
      message.error(errorText(err))
    }
  }

  if (!data) {
    return <Card size="small">正在加载实例…</Card>
  }

  const { cluster, nodes, params } = data
  const paramEntries = Object.entries(params ?? {})

  return (
    <div className="flex flex-col gap-4">
      <Card size="small" styles={{ body: { padding: 16 } }}>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex items-start gap-3">
            <Button type="text" size="small" icon={<ArrowLeft size={16} />} onClick={() => navigate(-1)} />
            <div>
              <div className="flex items-center gap-2">
                <span className="text-[16px] font-semibold" style={{ color: brand.text }}>
                  {cluster.name}
                </span>
                <StatusBadge status={cluster.status} size="normal" kind="cluster" />
              </div>
              <div className="mt-1 text-[12px]" style={{ color: brand.textMuted }}>
                {cluster.pluginName} · {cluster.topology} · 软件 {cluster.softwareVersion} · {cluster.nodeCount} 节点
              </div>
            </div>
          </div>
          <Space>
            <Button
              type="primary"
              icon={<Play size={14} />}
              loading={busy}
              onClick={() => deploy('deploy')}
              disabled={cluster.status === 'deploying'}
            >
              开始部署
            </Button>
            <Popconfirm
              title="强制重新部署？"
              description="将忽略所有步骤的幂等检查，重新执行全部动作。"
              okText="强制部署"
              cancelText="取消"
              onConfirm={() => deploy('deploy', true)}
            >
              <Button
                danger
                icon={<RefreshCw size={14} />}
                loading={busy}
                disabled={cluster.status === 'deploying'}
              >
                强制部署
              </Button>
            </Popconfirm>
            <Button icon={<RefreshCw size={14} />} loading={busy} onClick={() => deploy('verify')}>
              健康校验
            </Button>
            <Button
              icon={<Pencil size={14} />}
              onClick={() => navigate(`/clusters/${clusterId}/edit`)}
              disabled={cluster.status === 'deploying'}
            >
              修改参数
            </Button>
            <Popconfirm
              title="删除实例"
              description="仅删除平台记录，不会卸载目标机上的中间件。历史任务与日志会一并删除。"
              onConfirm={remove}
            >
              <Button danger icon={<Trash2 size={14} />} />
            </Popconfirm>
          </Space>
        </div>

        <Descriptions
          size="small"
          className="mt-3"
          column={{ xs: 1, sm: 2, md: 4 }}
          items={[
            { key: 'id', label: '实例 ID', children: `#${cluster.id}` },
            { key: 'created', label: '创建时间', children: dayjs(cluster.createdAt).format('YYYY-MM-DD HH:mm') },
            { key: 'updated', label: '更新时间', children: dayjs(cluster.updatedAt).format('YYYY-MM-DD HH:mm') },
            {
              key: 'task',
              label: '最近任务',
              children: cluster.lastTaskId ? (
                <a onClick={() => navigate(`/tasks/${cluster.lastTaskId}`)}>#{cluster.lastTaskId}</a>
              ) : (
                '-'
              ),
            },
          ]}
        />
      </Card>

      <Row gutter={[16, 16]}>
        <Col xs={24} xl={14}>
          <Card size="small" title="节点" styles={{ body: { padding: 0 } }}>
            <Table
              rowKey="id"
              size="small"
              pagination={false}
              dataSource={nodes}
              columns={[
                { title: '#', dataIndex: 'nodeIndex', width: 50 },
                { title: '主机', render: (_, row) => row.host?.name ?? `#${row.hostId}`, width: 160 },
                {
                  title: 'IP',
                  render: (_, row) => <span className="mono text-[12px]">{row.host?.ip ?? '-'}</span>,
                  width: 140,
                },
                {
                  title: '角色',
                  dataIndex: 'roles',
                  render: (roles: string[]) => (
                    <span className="flex flex-wrap gap-1">
                      {(roles?.length ? roles : ['-']).map((r) => (
                        <Tag key={r} bordered={false} style={{ fontSize: 11 }}>
                          {r}
                        </Tag>
                      ))}
                    </span>
                  ),
                },
              ]}
            />
          </Card>

          <Card size="small" title="实例参数" className="mt-4">
            <div className="grid grid-cols-1 gap-x-6 gap-y-2 md:grid-cols-2">
              {paramEntries.length === 0 && <span className="text-[12px]">无参数</span>}
              {paramEntries.map(([k, v]) => (
                <div key={k} className="flex items-baseline justify-between gap-3 border-b py-1" style={{ borderColor: '#F1F5F9' }}>
                  <span className="mono text-[11px]" style={{ color: brand.textMuted }}>
                    {k}
                  </span>
                  <span className="mono truncate text-[12px]" style={{ color: brand.text, maxWidth: 260 }}>
                    {String(v)}
                  </span>
                </div>
              ))}
            </div>
          </Card>
        </Col>

        <Col xs={24} xl={10}>
          <Card size="small" title="任务历史" styles={{ body: { padding: 0 } }}>
            <Table<Task>
              rowKey="id"
              size="small"
              pagination={false}
              dataSource={tasks}
              columns={[
                {
                  title: '任务',
                  dataIndex: 'id',
                  width: 80,
                  render: (v: number) => <span className="mono">#{v}</span>,
                },
                {
                  title: '类型',
                  dataIndex: 'type',
                  width: 80,
                  render: (t: string) => (t === 'deploy' ? '部署' : t === 'verify' ? '校验' : '续跑'),
                },
                {
                  title: '状态',
                  dataIndex: 'status',
                  width: 100,
                  render: (s: string) => <StatusBadge status={s} />,
                },
                {
                  title: '时间',
                  dataIndex: 'createdAt',
                  render: (v: string) => (
                    <span className="text-[12px]">{dayjs(v).format('MM-DD HH:mm')}</span>
                  ),
                },
              ]}
              locale={{
                emptyText: (
                  <EmptyState
                    title="尚未执行部署"
                    description="点击「开始部署」后，平台会按七个阶段依次执行并实时展示日志。"
                  />
                ),
              }}
              onRow={(row) => ({
                onClick: () => navigate(`/tasks/${row.id}`),
                style: { cursor: 'pointer' },
              })}
            />
          </Card>
        </Col>
      </Row>

      <Card
        size="small"
        title="健康校验"
        extra={
          data.health ? (
            <span className="flex items-center gap-2 text-[11px]" style={{ color: brand.textMuted }}>
              <StatusBadge status={data.health.status} />
              最近校验 {dayjs(data.health.updatedAt).format('MM-DD HH:mm:ss')} · 任务 #{data.health.taskId}
            </span>
          ) : null
        }
        styles={{ body: { padding: data.health ? 0 : 16 } }}
      >
        {!data.health ? (
          <EmptyState
            title="尚未执行健康校验"
            description="点击右上角「健康校验」或完成一次部署后，这里会按检查项展示最近一次校验结果。"
          />
        ) : (
          <Table<HealthCheckResult>
            rowKey={(row) => `${row.id}-${row.nodeIndex}`}
            size="small"
            pagination={false}
            dataSource={data.health.checks}
            columns={[
              {
                title: '检查项',
                render: (_, row) => (
                  <div>
                    <div className="text-[12px]">{row.name}</div>
                    <div className="mono text-[11px]" style={{ color: brand.textMuted }}>
                      {row.id}
                    </div>
                  </div>
                ),
              },
              {
                title: '级别',
                dataIndex: 'severity',
                width: 90,
                render: (v: string) => (
                  <Tag bordered={false} color={v === 'warning' ? 'orange' : 'default'} style={{ fontSize: 11 }}>
                    {v === 'warning' ? '告警' : '关键'}
                  </Tag>
                ),
              },
              {
                title: '主机',
                width: 170,
                render: (_, row) => (
                  <span className="mono text-[12px]">{row.hostName ?? row.host}</span>
                ),
              },
              {
                title: '状态',
                dataIndex: 'status',
                width: 100,
                render: (v: string) => <StatusBadge status={v} />,
              },
              {
                title: '耗时',
                dataIndex: 'durationMs',
                width: 80,
                render: (v: number) => <span className="text-[12px]">{v}ms</span>,
              },
              {
                title: '信息',
                dataIndex: 'message',
                render: (v?: string) => (
                  <span className="break-all text-[12px]" style={{ color: brand.textMuted }}>
                    {v || '-'}
                  </span>
                ),
              },
            ]}
          />
        )}
      </Card>
    </div>
  )
}
