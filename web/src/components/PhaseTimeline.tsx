import { CheckCircle2, Circle, Loader2, XCircle, MinusCircle } from 'lucide-react'
import type { StepExecution } from '../api/types'
import { brand } from '../theme'

const phaseLabel: Record<string, string> = {
  precheck: '前置校验',
  baseline: '系统基线',
  install: '安装',
  configure: '配置',
  start: '启动',
  cluster: '集群组建',
  verify: '健康校验',
}

interface PhaseInfo {
  name: string
  status: 'pending' | 'running' | 'succeeded' | 'failed' | 'skipped'
  ok: number
  fail: number
  skip: number
  total: number
  durationMs: number
}

export function computePhases(steps: StepExecution[]): PhaseInfo[] {
  const order: string[] = []
  const map = new Map<string, PhaseInfo>()
  steps.forEach((s) => {
    if (!map.has(s.phase)) {
      map.set(s.phase, {
        name: s.phase,
        status: 'pending',
        ok: 0,
        fail: 0,
        skip: 0,
        total: 0,
        durationMs: 0,
      })
      order.push(s.phase)
    }
    const p = map.get(s.phase)!
    p.total += 1
    p.durationMs += s.durationMs || 0
    if (s.status === 'succeeded') p.ok += 1
    // warning 级健康检查失败仅告警，不计入阶段失败
    else if (s.status === 'failed' && s.errorCode === 'health_warning') p.skip += 1
    else if (s.status === 'failed' || s.status === 'canceled') p.fail += 1
    else if (s.status === 'skipped') p.skip += 1
  })

  const phases = order.map((name) => map.get(name)!).sort(
    (a, b) => phaseIndex(a.name) - phaseIndex(b.name),
  )
  phases.forEach((p) => {
    if (p.fail > 0) p.status = 'failed'
    else if (p.ok + p.skip === p.total) p.status = p.ok > 0 ? 'succeeded' : 'skipped'
    else if (p.ok + p.skip + p.fail === 0) p.status = 'pending'
    else p.status = 'running'
  })
  return phases
}

function phaseIndex(name: string) {
  const idx = ['precheck', 'baseline', 'install', 'configure', 'start', 'cluster', 'verify'].indexOf(name)
  return idx < 0 ? 99 : idx
}

const statusMeta = {
  pending: { Icon: Circle, color: '#94A3B8', label: '等待' },
  running: { Icon: Loader2, color: brand.info, label: '执行中' },
  succeeded: { Icon: CheckCircle2, color: brand.success, label: '完成' },
  failed: { Icon: XCircle, color: brand.danger, label: '失败' },
  skipped: { Icon: MinusCircle, color: '#64748B', label: '跳过' },
}

export default function PhaseTimeline({ phases }: { phases: PhaseInfo[] }) {
  return (
    <div className="flex flex-col">
      {phases.map((p, idx) => {
        const meta = statusMeta[p.status]
        const Icon = meta.Icon
        const running = p.status === 'running'
        return (
          <div key={p.name} className="flex gap-3">
            <div className="flex flex-col items-center">
              <Icon
                size={16}
                color={meta.color}
                className={running ? 'animate-spin' : undefined}
                style={{ marginTop: 2 }}
              />
              {idx < phases.length - 1 && (
                <div
                  style={{
                    width: 1,
                    flex: 1,
                    minHeight: 22,
                    background: p.status === 'succeeded' ? '#BBF7D0' : brand.border,
                  }}
                />
              )}
            </div>
            <div className="pb-3">
              <div className="flex items-center gap-2">
                <span className="text-[13px] font-medium" style={{ color: brand.text }}>
                  {phaseLabel[p.name] ?? p.name}
                </span>
                <span className="text-[11px]" style={{ color: meta.color }}>
                  {meta.label}
                </span>
              </div>
              <div className="mt-0.5 text-[11px]" style={{ color: '#94A3B8' }}>
                {p.ok}/{p.total} 成功
                {p.skip > 0 ? ` · ${p.skip} 跳过` : ''}
                {p.fail > 0 ? ` · ${p.fail} 失败` : ''}
                {p.durationMs > 0 ? ` · ${(p.durationMs / 1000).toFixed(1)}s` : ''}
              </div>
            </div>
          </div>
        )
      })}
    </div>
  )
}

export { phaseLabel }
