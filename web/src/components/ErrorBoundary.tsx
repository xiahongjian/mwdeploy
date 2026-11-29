import { Component } from 'react'
import type { ErrorInfo, ReactNode } from 'react'
import { AlertTriangle, Home, RotateCw } from 'lucide-react'
import { brand } from '../theme'

interface Props {
  children: ReactNode
  /** 路由变化时清除错误状态，避免一次异常导致整个会话不可用 */
  resetKey?: string
  title?: string
}

interface State {
  error: Error | null
  componentStack: string
}

export default class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null, componentStack: '' }

  static getDerivedStateFromError(error: Error): Partial<State> {
    return { error }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error('页面渲染出错', error, info.componentStack)
    this.setState({ componentStack: info.componentStack ?? '' })
  }

  componentDidUpdate(prev: Props) {
    if (this.state.error && prev.resetKey !== this.props.resetKey) {
      this.setState({ error: null, componentStack: '' })
    }
  }

  private goHome = () => {
    window.location.href = '/'
  }

  private reload = () => {
    window.location.reload()
  }

  render() {
    const { error, componentStack } = this.state
    if (!error) {
      return this.props.children
    }

    const stack = componentStack
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean)
      .slice(0, 6)
      .join('\n')

    return (
      <div className="flex min-h-[340px] items-center justify-center p-6">
        <div className="panel w-full max-w-2xl p-6">
          <div className="flex items-start gap-3">
            <div
              className="flex h-10 w-10 flex-none items-center justify-center rounded-lg"
              style={{ background: '#FEF2F2', color: brand.danger }}
            >
              <AlertTriangle size={20} />
            </div>
            <div className="min-w-0 flex-1">
              <div className="text-[15px] font-semibold" style={{ color: brand.text }}>
                {this.props.title ?? '页面渲染出错'}
              </div>
              <div className="mt-1 break-words text-[13px]" style={{ color: brand.danger }}>
                {error.message || '未知错误'}
              </div>
              <div className="mt-1 text-[12px]" style={{ color: brand.textMuted }}>
                页面已停止渲染以避免影响其他功能，可切换其他菜单或返回首页。
              </div>
            </div>
          </div>

          {stack && (
            <pre
              className="thin-scroll mono mt-4 max-h-40 overflow-auto rounded-md p-3 text-[11px]"
              style={{ background: '#0B1220', color: '#CBD5E1' }}
            >
              {stack}
            </pre>
          )}

          <div className="mt-4 flex gap-2">
            <button
              type="button"
              onClick={this.goHome}
              className="inline-flex cursor-pointer items-center gap-1 rounded-md px-3 py-1.5 text-[13px] text-white"
              style={{ background: brand.primary }}
            >
              <Home size={14} />
              返回首页
            </button>
            <button
              type="button"
              onClick={this.reload}
              className="inline-flex cursor-pointer items-center gap-1 rounded-md border px-3 py-1.5 text-[13px]"
              style={{ borderColor: brand.border, color: brand.text }}
            >
              <RotateCw size={14} />
              重新加载
            </button>
          </div>
        </div>
      </div>
    )
  }
}
