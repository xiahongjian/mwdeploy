import { useCallback, useEffect, useState } from 'react'
import { Card, Col, Progress, Row, Select, Table, Tooltip } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import type { ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { ArrowUpRight, CheckCircle2, Gauge, Timer, XCircle } from 'lucide-react'
import dayjs from 'dayjs'
import { api, errorText } from '../api/client'
import type { ObservabilitySummary } from '../api/types'
import EmptyState from '../components/EmptyState'
import { brand } from '../theme'

const statusText: Record<string, string> = {
  succeeded: '成功',
  failed: '失败',
  partial: '部分失败',
  canceled: '已取消',
  skipped: '跳过',
  running: '运行中',
}

const statusColor: Record<string, string> = {
  succeeded: brand.success,
  failed: brand.danger,
  partial: brand.warning,
  canceled: '#64748B',
  skipped: '#64748B',
}

export default function ObservabilityPanel() {
  const navigate = useNavigate()
  const [days, setDays] = useState(30)
  const [topN, setTopN] = useState(8)
  const [data, setData] = useState<ObservabilitySummary | null>(null)
  const [loading, setLoading] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get<ObservabilitySummary>('/observability/summary', {
        params: { days, topN },
      })
      setData(res.data)
    } catch (err) {
      console.error(errorText(err))
    } finally {
      setLoading(false)
    }
  }, [days, topN])

  useEffect(() => {
    load()
  }, [load])

  const terminal = (data?.succeeded ?? 0) + (data?.failed ?? 0) + (data?.canceled ?? 0)
  const rate = data?.successRate ?? 0
  const barWidths = {
    ok: terminal ? ((data?.succeeded ?? 0) / terminal) * 100 : 0,
    fail: terminal ? ((data?.failed ?? 0) / terminal) * 100 : 0,
    cancel: terminal ? ((data?.canceled ?? 0) / terminal) * 100 : 0,
  }
  const maxMs = Math.max(1, ...(data?.slowSteps ?? []).map((s) => s.durationMs))

  const columns: ColumnsType<ObservabilitySummary['slowSteps'][number]> = [
    {
      title: '#',
      dataIndex: 'taskId',
      width: 62,
      render: (id: number) => (
        <a
          className="mono text-[11px]"
          onClick={(e) => {
            e.stopPropagation()
            navigate(`/tasks/${id}`)
          }}
        >
          #{id}
        </a>
      ),
    },
    {
      title: '阶段',
      dataIndex: 'phase',
      width: 88,
      render: (p: string) => <span className="text-[11px]" style={{ color: brand.textMuted }}>{p}</span>,
    },
    {
      title: '步骤',
      dataIndex: 'stepName',
      ellipsis: true,
      render: (v: string, row) => (
        <Tooltip title={row.stepId}>
          <div>
            <div className="truncate text-[12px]" style={{ color: brand.text }}>
              {v || row.stepId}
            </div>
            <div className="mono truncate text-[10px]" style={{ color: '#94A3B8' }}>
              {row.stepId}
            </div>
          </div>
        </Tooltip>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 84,
      render: (s: string) => (
        <span className="text-[11px]" style={{ color: statusColor[s] ?? brand.textMuted }}>
          {statusText[s] ?? s}
        </span>
      ),
    },
    {
      title: '耗时',
      dataIndex: 'durationMs',
      width: 130,
      render: (ms: number) => (
        <div className="flex items-center gap-2">
          <div className="h-1.5 flex-1 overflow-hidden rounded-full" style={{ background: '#F1F5F9' }}>
            <div
              className="h-full rounded-full"
              style={{
                width: `${Math.max(6, (ms / maxMs) * 100)}%`,
                background: ms >= 10000 ? brand.danger : ms >= 3000 ? brand.accent : brand.secondary,
              }}
            />
          </div>
          <span className="mono w-12 text-right text-[11px]" style={{ color: brand.text }}>
            {ms >= 1000 ? `${(ms / 1000).toFixed(1)}s` : `${ms}ms`}
          </span>
        </div>
      ),
    },
    {
      title: '开始时间',
      dataIndex: 'startedAt',
      width: 110,
      render: (v?: string) => (
        <span className="text-[11px]" style={{ color: '#94A3B8' }}>
          {v ? dayjs(v).format('MM-DD HH:mm') : '-'}
        </span>
      ),
    },
  ]

  return (
    <Row gutter={[16, 16]} align="stretch">
      <Col xs={24} lg={8}>
        <Card
          size="small"
          title={
            <span className="flex items-center gap-2 text-[13px] font-medium">
              <Gauge size={15} style={{ color: brand.primary }} /> 任务成功率
            </span>
          }
          extra={
            <Select
              size="small"
              variant="borderless"
              value={days}
              onChange={setDays}
              style={{ width: 88, fontSize: 12 }}
              options={[
                { value: 7, label: '近 7 天' },
                { value: 30, label: '近 30 天' },
                { value: 90, label: '近 90 天' },
              ]}
            />
          }
          styles={{ body: { padding: '16px 16px 14px', display: 'flex', flexDirection: 'column', height: 332 } }}
        >
          <div className="flex items-center gap-5">
            <Progress
              type="circle"
              size={104}
              strokeWidth={8}
              percent={Math.round(rate)}
              strokeColor={rate >= 80 ? brand.success : rate >= 50 ? brand.accent : brand.danger}
              trailColor="#F1F5F9"
              format={(p) => (
                <div className="leading-tight">
                  <div className="text-[22px] font-semibold" style={{ color: brand.text }}>
                    {p ?? 0}%
                  </div>
                  <div className="text-[10px]" style={{ color: '#94A3B8' }}>
                    成功率
                  </div>
                </div>
              )}
            />
            <div className="flex flex-1 flex-col gap-2.5 text-[12px]">
              <StatLine icon={<CheckCircle2 size={14} color={brand.success} />} label="成功" value={data?.succeeded ?? 0} color={brand.success} />
              <StatLine icon={<XCircle size={14} color={brand.danger} />} label="失败" value={data?.failed ?? 0} color={brand.danger} />
              <StatLine icon={<span className="inline-block h-3 w-3 rounded-full" style={{ background: '#94A3B8' }} />} label="取消" value={data?.canceled ?? 0} color={brand.textMuted} />
              <div className="pt-1 text-[11px]" style={{ color: '#94A3B8' }}>
                终态任务 <span className="mono">{terminal}</span> · 窗口创建 <span className="mono">{data?.total ?? 0}</span>
              </div>
            </div>
          </div>

          <div className="mt-auto pt-4">
            <div className="mb-2 flex items-center justify-between text-[11px]" style={{ color: brand.textMuted }}>
              <span>终态分布</span>
              <span className="mono">成功率 = 成功 / 终态</span>
            </div>
            <div className="flex h-2 overflow-hidden rounded-full" style={{ background: '#F1F5F9' }}>
              {barWidths.ok > 0 && <div style={{ width: `${barWidths.ok}%`, background: brand.success }} />}
              {barWidths.fail > 0 && <div style={{ width: `${barWidths.fail}%`, background: brand.danger }} />}
              {barWidths.cancel > 0 && <div style={{ width: `${barWidths.cancel}%`, background: '#94A3B8' }} />}
            </div>
            <div
              className="mt-3 flex items-center justify-between rounded-md px-2.5 py-1.5 text-[11px]"
              style={{ background: '#F8FAFC', color: '#94A3B8' }}
            >
              <span>Prometheus 指标</span>
              <a
                href="/metrics"
                target="_blank"
                rel="noreferrer"
                className="mono inline-flex items-center gap-0.5"
                style={{ color: brand.primary }}
              >
                GET /metrics <ArrowUpRight size={11} />
              </a>
            </div>
          </div>
        </Card>
      </Col>
      <Col xs={24} lg={16}>
        <Card
          size="small"
          title={
            <span className="flex items-center gap-2 text-[13px] font-medium">
              <Timer size={15} style={{ color: brand.primary }} /> 慢步骤 Top {topN}
            </span>
          }
          extra={
            <Select
              size="small"
              variant="borderless"
              value={topN}
              onChange={setTopN}
              style={{ width: 96, fontSize: 12 }}
              options={[
                { value: 5, label: 'Top 5' },
                { value: 8, label: 'Top 8' },
                { value: 10, label: 'Top 10' },
              ]}
            />
          }
          styles={{ body: { padding: 0 } }}
        >
          <div className="thin-scroll" style={{ maxHeight: 332, overflowY: 'auto' }}>
            <Table
              rowKey="id"
              size="small"
              loading={loading}
              columns={columns}
              dataSource={data?.slowSteps ?? []}
              pagination={false}
              scroll={{ x: 620 }}
              locale={{
                emptyText: (
                  <EmptyState title="暂无步骤耗时数据" description="执行过的步骤会按耗时排序展示在此。" />
                ),
              }}
              onRow={(row) => ({ onClick: () => navigate(`/tasks/${row.taskId}`), style: { cursor: 'pointer' } })}
            />
          </div>
        </Card>
      </Col>
    </Row>
  )
}

function StatLine({ icon, label, value, color }: { icon: ReactNode; label: string; value: number; color: string }) {
  return (
    <div className="flex items-center justify-between">
      <span className="flex items-center gap-2" style={{ color: brand.textMuted }}>
        {icon}
        {label}
      </span>
      <span className="mono text-[15px] font-semibold" style={{ color }}>
        {value}
      </span>
    </div>
  )
}
