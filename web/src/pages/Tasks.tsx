import { useCallback, useEffect, useState } from 'react'
import { App as AntdApp, Button, Card, Input, Select, Space, Table, Tag } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useNavigate } from 'react-router-dom'
import dayjs from 'dayjs'
import { api, errorText } from '../api/client'
import type { Cluster, Page, Task } from '../api/types'
import StatusBadge from '../components/StatusBadge'
import EmptyState from '../components/EmptyState'

export default function Tasks() {
  const navigate = useNavigate()
  const { message } = AntdApp.useApp()
  const [items, setItems] = useState<Task[]>([])
  const [clusters, setClusters] = useState<Record<number, string>>({})
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [status, setStatus] = useState<string | undefined>()
  const [type, setType] = useState<string | undefined>()
  const [loading, setLoading] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get<Page<Task>>('/tasks', {
        params: { page, pageSize, status, type },
      })
      setItems(res.data.items)
      setTotal(res.data.total)
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setLoading(false)
    }
  }, [page, pageSize, status, type, message])

  useEffect(() => {
    load()
  }, [load])

  useEffect(() => {
    api
      .get<Page<Cluster>>('/clusters', { params: { pageSize: 100 } })
      .then((res) => {
        const map: Record<number, string> = {}
        res.data.items.forEach((c) => {
          map[c.id] = c.name
        })
        setClusters(map)
      })
      .catch(() => undefined)
  }, [])

  useEffect(() => {
    const timer = setInterval(() => {
      if (items.some((t) => t.status === 'running' || t.status === 'pending')) {
        load()
      }
    }, 3000)
    return () => clearInterval(timer)
  }, [items, load])

  const columns: ColumnsType<Task> = [
    {
      title: '任务',
      dataIndex: 'id',
      width: 90,
      render: (id: number) => <span className="mono">#{id}</span>,
    },
    {
      title: '实例',
      dataIndex: 'clusterId',
      width: 180,
      render: (id: number) => clusters[id] ?? `#${id}`,
    },
    {
      title: '类型',
      dataIndex: 'type',
      width: 100,
      render: (t: string) => (
        <Tag bordered={false} style={{ fontSize: 11 }}>
          {t === 'deploy' ? '部署' : t === 'verify' ? '校验' : '续跑'}
        </Tag>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (s: string) => <StatusBadge status={s} />,
    },
    {
      title: '阶段',
      dataIndex: 'phase',
      width: 110,
      render: (p?: string) => (p ? <span className="text-[12px]">{p}</span> : '-'),
    },
    {
      title: '进度',
      dataIndex: 'progress',
      width: 90,
      render: (p: number) => <span className="mono text-[12px]">{p}%</span>,
    },
    {
      title: '创建时间',
      dataIndex: 'createdAt',
      width: 150,
      render: (v: string) => <span className="text-[12px]">{dayjs(v).format('MM-DD HH:mm:ss')}</span>,
    },
    {
      title: '错误',
      dataIndex: 'errorMessage',
      ellipsis: true,
      render: (m?: string) => (
        <span className="text-[12px]" style={{ color: m ? '#B91C1C' : '#94A3B8' }}>
          {m ?? '-'}
        </span>
      ),
    },
  ]

  return (
    <div className="flex flex-col gap-4">
      <Card size="small" styles={{ body: { padding: 16 } }}>
        <Space wrap>
          <Select
            allowClear
            placeholder="状态"
            style={{ width: 140 }}
            value={status}
            onChange={(v) => {
              setPage(1)
              setStatus(v)
            }}
            options={[
              { value: 'running', label: '执行中' },
              { value: 'succeeded', label: '成功' },
              { value: 'failed', label: '失败' },
              { value: 'canceled', label: '已取消' },
            ]}
          />
          <Select
            allowClear
            placeholder="类型"
            style={{ width: 140 }}
            value={type}
            onChange={(v) => {
              setPage(1)
              setType(v)
            }}
            options={[
              { value: 'deploy', label: '部署' },
              { value: 'verify', label: '健康校验' },
              { value: 'retry', label: '续跑' },
            ]}
          />
          <Button onClick={load}>刷新</Button>
        </Space>
      </Card>

      <Card size="small" styles={{ body: { padding: 0 } }}>
        <Table<Task>
          rowKey="id"
          size="small"
          loading={loading}
          columns={columns}
          dataSource={items}
          pagination={{
            current: page,
            pageSize,
            total,
            showSizeChanger: true,
            showTotal: (t) => `共 ${t} 个任务`,
            onChange: (p, ps) => {
              setPage(p)
              setPageSize(ps)
            },
          }}
          locale={{
            emptyText: (
              <EmptyState
                title="还没有任务"
                description="在实例详情页点击「开始部署」后会生成任务，执行过程与日志都会记录在这里。"
                action={
                  <Button type="primary" onClick={() => navigate('/clusters')}>
                    查看实例
                  </Button>
                }
              />
            ),
          }}
          onRow={(row) => ({
            onClick: () => navigate(`/tasks/${row.id}`),
            style: { cursor: 'pointer' },
          })}
        />
      </Card>
    </div>
  )
}
