import { Table, Tag } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import type { StepExecution } from '../api/types'
import StatusBadge from './StatusBadge'
import { brand } from '../theme'

export default function StepTable({
  steps,
  hostNames,
}: {
  steps: StepExecution[]
  hostNames: Record<number, string>
}) {
  const columns: ColumnsType<StepExecution> = [
    {
      title: '步骤',
      dataIndex: 'stepName',
      render: (name: string, row) => (
        <div className="leading-tight">
          <span className="text-[13px]">{name}</span>
          <div className="mono text-[11px]" style={{ color: '#94A3B8' }}>
            {row.stepId}
          </div>
        </div>
      ),
    },
    {
      title: '阶段',
      dataIndex: 'phase',
      width: 100,
      render: (p: string) => (
        <Tag bordered={false} style={{ fontSize: 11 }}>
          {p}
        </Tag>
      ),
    },
    {
      title: '主机',
      dataIndex: 'hostId',
      width: 140,
      render: (id: number) => (
        <span className="text-[12px]">{hostNames[id] ?? `#${id}`}</span>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (s: string, row) => (
        <span className="flex flex-col gap-0.5">
          <StatusBadge status={s} />
          {row.skipReason === 'already_done' && (
            <span className="text-[10px]" style={{ color: '#94A3B8' }}>
              幂等跳过
            </span>
          )}
        </span>
      ),
    },
    {
      title: '尝试',
      dataIndex: 'attempt',
      width: 70,
      render: (a: number) => <span className="mono text-[12px]">{a + 1}</span>,
    },
    {
      title: '耗时',
      dataIndex: 'durationMs',
      width: 90,
      render: (ms: number) =>
        ms > 0 ? <span className="mono text-[12px]">{(ms / 1000).toFixed(1)}s</span> : '-',
    },
    {
      title: '退出码',
      dataIndex: 'exitCode',
      width: 80,
      render: (c?: number) => (c === undefined ? '-' : <span className="mono text-[12px]">{c}</span>),
    },
  ]

  return (
    <Table<StepExecution>
      rowKey="id"
      size="small"
      columns={columns}
      dataSource={steps}
      pagination={{ pageSize: 20, size: 'small', showSizeChanger: false }}
      expandable={{
        rowExpandable: (row) => Boolean(row.errorMessage),
        expandedRowRender: (row) => (
          <div className="rounded p-2" style={{ background: '#FEF2F2', border: '1px solid #FECACA' }}>
            <div className="text-[12px] font-medium" style={{ color: brand.danger }}>
              {row.errorCode ?? 'error'}
            </div>
            <pre className="mono m-0 mt-1 whitespace-pre-wrap text-[12px]" style={{ color: '#7F1D1D' }}>
              {row.errorMessage}
            </pre>
          </div>
        ),
      }}
      locale={{ emptyText: '暂无步骤记录' }}
    />
  )
}
