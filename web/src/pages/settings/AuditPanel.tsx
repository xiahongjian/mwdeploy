import { useCallback, useEffect, useState } from 'react'
import { Button, Card, DatePicker, Input, Select, Space, Table, Tag } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { RefreshCw } from 'lucide-react'
import dayjs from 'dayjs'
import { api, errorText } from '../../api/client'
import type { AuditLog, Page } from '../../api/types'
import EmptyState from '../../components/EmptyState'
import { brand } from '../../theme'

export default function AuditPanel() {
  const [items, setItems] = useState<AuditLog[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [loading, setLoading] = useState(false)
  const [actions, setActions] = useState<string[]>([])
  const [action, setAction] = useState<string | undefined>(undefined)
  const [actorName, setActorName] = useState('')
  const [range, setRange] = useState<[dayjs.Dayjs | null, dayjs.Dayjs | null] | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const params: Record<string, unknown> = { page, pageSize: 20 }
      if (action) params.action = action
      if (actorName.trim()) params.actorName = actorName.trim()
      if (range?.[0]) params.from = range[0].unix()
      if (range?.[1]) params.to = range[1].endOf('day').unix()
      const res = await api.get<Page<AuditLog>>('/audits', { params })
      setItems(res.data.items)
      setTotal(res.data.total)
    } catch (err) {
      console.error(errorText(err))
    } finally {
      setLoading(false)
    }
  }, [page, action, actorName, range])

  useEffect(() => {
    load()
  }, [load])

  useEffect(() => {
    api
      .get<{ items: string[] }>('/audits/actions')
      .then((res) => setActions(res.data.items ?? []))
      .catch(() => undefined)
  }, [])

  const columns: ColumnsType<AuditLog> = [
    {
      title: '时间',
      dataIndex: 'createdAt',
      width: 160,
      render: (v: string) => <span className="text-[12px]">{dayjs(v).format('MM-DD HH:mm:ss')}</span>,
    },
    {
      title: '操作人',
      dataIndex: 'actorName',
      width: 110,
      render: (v: string) => <span className="text-[12px]">{v || '-'}</span>,
    },
    {
      title: '操作',
      dataIndex: 'action',
      ellipsis: true,
      render: (v: string) => <span className="mono text-[11px]">{v}</span>,
    },
    {
      title: '目标',
      width: 130,
      render: (_, row) =>
        row.targetType ? (
          <span className="mono text-[11px]">{`${row.targetType}:${row.targetId || '-'}`}</span>
        ) : (
          <span className="text-[12px]" style={{ color: brand.textMuted }}>
            -
          </span>
        ),
    },
    {
      title: '结果',
      width: 80,
      render: (_, row) => {
        const status = Number(row.detail?.status ?? 0)
        const ok = status >= 200 && status < 400
        return (
          <Tag bordered={false} color={status ? (ok ? 'green' : 'red') : 'default'} style={{ fontSize: 11 }}>
            {status || '-'}
          </Tag>
        )
      },
    },
    {
      title: '来源 IP',
      dataIndex: 'ip',
      width: 120,
      render: (v: string) => <span className="mono text-[11px]">{v || '-'}</span>,
    },
    {
      title: 'Request ID',
      dataIndex: 'requestId',
      width: 130,
      render: (v: string) => (
        <span className="mono text-[11px]" title={v}>
          {v ? v.slice(0, 12) : '-'}
        </span>
      ),
    },
  ]

  return (
    <Card size="small" styles={{ body: { padding: 0 } }}>
      <div
        className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
        style={{ borderBottom: `1px solid ${brand.border}` }}
      >
        <Space size={8} wrap>
          <Select
            allowClear
            size="small"
            placeholder="全部操作"
            style={{ width: 260 }}
            value={action}
            onChange={(v) => {
              setAction(v)
              setPage(1)
            }}
            options={actions.map((a) => ({ value: a, label: a }))}
          />
          <Input.Search
            size="small"
            placeholder="操作人"
            style={{ width: 150 }}
            allowClear
            value={actorName}
            onChange={(e) => {
              setActorName(e.target.value)
              setPage(1)
            }}
          />
          <DatePicker.RangePicker
            size="small"
            value={range}
            onChange={(v) => {
              setRange(v)
              setPage(1)
            }}
          />
        </Space>
        <Button size="small" icon={<RefreshCw size={13} />} onClick={load}>
          刷新
        </Button>
      </div>
      <Table<AuditLog>
        rowKey="id"
        size="small"
        loading={loading}
        columns={columns}
        dataSource={items}
        pagination={{
          current: page,
          pageSize: 20,
          total,
          size: 'small',
          onChange: setPage,
          showTotal: (t) => `共 ${t} 条`,
        }}
        locale={{
          emptyText: (
            <EmptyState title="暂无审计记录" description="登录及所有写操作（创建/修改/删除、部署任务等）都会自动记录在此。" />
          ),
        }}
        expandable={{
          expandedRowRender: (row) => (
            <pre className="mono text-[11px]" style={{ margin: 0, whiteSpace: 'pre-wrap', color: brand.textMuted }}>
              {JSON.stringify(row.detail ?? {}, null, 2)}
            </pre>
          ),
          rowExpandable: (row) => !!row.detail && Object.keys(row.detail).length > 0,
        }}
      />
    </Card>
  )
}
