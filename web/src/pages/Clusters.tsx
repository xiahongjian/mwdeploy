import { useCallback, useEffect, useState } from 'react'
import { App as AntdApp, Button, Card, Input, Select, Space, Table, Tag } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useNavigate } from 'react-router-dom'
import { Plus } from 'lucide-react'
import dayjs from 'dayjs'
import { api, errorText } from '../api/client'
import type { Cluster, Page } from '../api/types'
import StatusBadge from '../components/StatusBadge'
import EmptyState from '../components/EmptyState'

export default function Clusters() {
  const navigate = useNavigate()
  const { message } = AntdApp.useApp()
  const [items, setItems] = useState<Cluster[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [keyword, setKeyword] = useState('')
  const [status, setStatus] = useState<string | undefined>()
  const [loading, setLoading] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get<Page<Cluster>>('/clusters', {
        params: { page, pageSize, keyword: keyword || undefined, status },
      })
      setItems(res.data.items)
      setTotal(res.data.total)
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setLoading(false)
    }
  }, [page, pageSize, keyword, status, message])

  useEffect(() => {
    load()
  }, [load])

  const columns: ColumnsType<Cluster> = [
    {
      title: '实例',
      dataIndex: 'name',
      width: 200,
      render: (name: string, row) => (
        <div className="leading-tight">
          <a className="text-[13px] font-medium" onClick={() => navigate(`/clusters/${row.id}`)}>
            {name}
          </a>
          <div className="mono text-[11px]" style={{ color: '#94A3B8' }}>
            #{row.id}
          </div>
        </div>
      ),
    },
    {
      title: '中间件',
      width: 160,
      render: (_, row) => (
        <span className="text-[12px]">
          {row.pluginName} <span style={{ color: '#94A3B8' }}>v{row.softwareVersion}</span>
        </span>
      ),
    },
    {
      title: '拓扑',
      dataIndex: 'topology',
      width: 140,
      render: (t: string) => (
        <Tag bordered={false} style={{ fontSize: 11 }}>
          {t}
        </Tag>
      ),
    },
    { title: '节点数', dataIndex: 'nodeCount', width: 80 },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (s: string) => <StatusBadge status={s} kind="cluster" />,
    },
    {
      title: '创建时间',
      dataIndex: 'createdAt',
      width: 140,
      render: (v: string) => <span className="text-[12px]">{dayjs(v).format('YYYY-MM-DD HH:mm')}</span>,
    },
    {
      title: '操作',
      width: 100,
      render: (_, row) => (
        <Button size="small" type="link" onClick={() => navigate(`/clusters/${row.id}`)}>
          详情
        </Button>
      ),
    },
  ]

  return (
    <div className="flex flex-col gap-4">
      <Card size="small" styles={{ body: { padding: 16 } }}>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <Space wrap>
            <Input.Search
              allowClear
              placeholder="搜索实例名称"
              style={{ width: 240 }}
              onSearch={(v) => {
                setPage(1)
                setKeyword(v)
              }}
            />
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
                { value: 'draft', label: '未部署' },
                { value: 'deploying', label: '部署中' },
                { value: 'running', label: '已完成' },
                { value: 'failed', label: '失败' },
              ]}
            />
          </Space>
          <Button type="primary" icon={<Plus size={14} />} onClick={() => navigate('/clusters/new')}>
            创建部署
          </Button>
        </div>
      </Card>

      <Card size="small" styles={{ body: { padding: 0 } }}>
        <Table<Cluster>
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
            showTotal: (t) => `共 ${t} 个`,
            onChange: (p, ps) => {
              setPage(p)
              setPageSize(ps)
            },
          }}
          locale={{
            emptyText: (
              <EmptyState
                title="还没有部署实例"
                description="从中间件目录选择一种中间件，按向导选择主机、填写参数即可创建部署实例。"
                action={
                  <Button type="primary" onClick={() => navigate('/catalog')}>
                    浏览中间件目录
                  </Button>
                }
              />
            ),
          }}
          onRow={(row) => ({
            onClick: () => navigate(`/clusters/${row.id}`),
            style: { cursor: 'pointer' },
          })}
        />
      </Card>
    </div>
  )
}
