import type { ReactNode } from 'react'
import { Inbox } from 'lucide-react'
import { brand } from '../theme'

export default function EmptyState({
  title,
  description,
  action,
  icon,
  compact,
}: {
  title: string
  description?: string
  action?: ReactNode
  icon?: ReactNode
  compact?: boolean
}) {
  return (
    <div className={`flex flex-col items-center justify-center px-6 text-center ${compact ? 'py-8' : 'py-14'}`}>
      <div
        className={`flex h-12 w-12 items-center justify-center rounded-xl ${compact ? 'mb-3' : 'mb-4'}`}
        style={{ background: '#EFF6FF', color: brand.primary }}
      >
        {icon ?? <Inbox size={22} />}
      </div>
      <div className="text-[15px] font-medium" style={{ color: brand.text }}>
        {title}
      </div>
      {description && (
        <div className="mt-1 max-w-md text-[13px] leading-6" style={{ color: brand.textMuted }}>
          {description}
        </div>
      )}
      {action && <div className="mt-5">{action}</div>}
    </div>
  )
}
