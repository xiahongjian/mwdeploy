import {
  Ban,
  CheckCircle2,
  Circle,
  Loader2,
  MinusCircle,
  RotateCw,
  XCircle,
  AlertTriangle,
} from 'lucide-react'
import { brand } from '../theme'

type Kind =
  | 'pending'
  | 'running'
  | 'retrying'
  | 'succeeded'
  | 'partial'
  | 'failed'
  | 'skipped'
  | 'canceled'
  | 'unknown'
  | 'reachable'
  | 'unreachable'
  | 'draft'
  | 'deploying'
  | 'loaded'
  | 'invalid'
  | 'incompatible'
  | 'untrusted'
  | 'passed'
  | 'warning'

interface Spec {
  label: string
  color: string
  bg: string
  Icon: typeof Circle
  spin?: boolean
}

const specs: Record<string, Spec> = {
  pending: { label: '等待中', color: '#475569', bg: '#F1F5F9', Icon: Circle },
  running: { label: '执行中', color: brand.info, bg: '#EFF6FF', Icon: Loader2, spin: true },
  deploying: { label: '部署中', color: brand.info, bg: '#EFF6FF', Icon: Loader2, spin: true },
  retrying: { label: '重试中', color: brand.warning, bg: '#FFFBEB', Icon: RotateCw, spin: true },
  succeeded: { label: '成功', color: brand.success, bg: '#F0FDF4', Icon: CheckCircle2 },
  partial: { label: '部分成功', color: brand.warning, bg: '#FFFBEB', Icon: AlertTriangle },
  failed: { label: '失败', color: brand.danger, bg: '#FEF2F2', Icon: XCircle },
  skipped: { label: '已跳过', color: '#64748B', bg: '#F8FAFC', Icon: MinusCircle },
  canceled: { label: '已取消', color: '#475569', bg: '#F1F5F9', Icon: Ban },
  unknown: { label: '未探测', color: '#64748B', bg: '#F8FAFC', Icon: Circle },
  reachable: { label: '可达', color: brand.success, bg: '#F0FDF4', Icon: CheckCircle2 },
  unreachable: { label: '不可达', color: brand.danger, bg: '#FEF2F2', Icon: XCircle },
  draft: { label: '未部署', color: '#475569', bg: '#F1F5F9', Icon: Circle },
  loaded: { label: '已加载', color: brand.success, bg: '#F0FDF4', Icon: CheckCircle2 },
  invalid: { label: '校验失败', color: brand.danger, bg: '#FEF2F2', Icon: XCircle },
  incompatible: { label: '版本不兼容', color: brand.warning, bg: '#FFFBEB', Icon: AlertTriangle },
  untrusted: { label: '未受信任', color: brand.danger, bg: '#FEF2F2', Icon: XCircle },
  passed: { label: '通过', color: brand.success, bg: '#F0FDF4', Icon: CheckCircle2 },
  warning: { label: '告警', color: brand.warning, bg: '#FFFBEB', Icon: AlertTriangle },
}

const clusterRunning: Spec = {
  label: '已完成',
  color: brand.success,
  bg: '#F0FDF4',
  Icon: CheckCircle2,
}

export function statusLabel(status: string): string {
  return specs[status]?.label ?? status
}

export default function StatusBadge({
  status,
  text,
  size = 'small',
  kind = 'task',
}: {
  status: string
  text?: string
  size?: 'small' | 'normal'
  kind?: 'task' | 'cluster'
}) {
  const spec = kind === 'cluster' && status === 'running' ? clusterRunning : specs[status] ?? specs.unknown
  const Icon = spec.Icon
  return (
    <span
      className="inline-flex items-center gap-1 rounded-full"
      style={{
        color: spec.color,
        background: spec.bg,
        padding: size === 'small' ? '1px 8px' : '3px 10px',
        fontSize: size === 'small' ? 12 : 13,
        lineHeight: 1.6,
        fontWeight: 500,
        whiteSpace: 'nowrap',
      }}
    >
      <Icon size={13} className={spec.spin ? 'animate-spin' : undefined} />
      {text ?? spec.label}
    </span>
  )
}
