import { useCallback, useEffect, useRef, useState } from 'react'
import { Button, Select, Space, Switch, Tag } from 'antd'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { Download, Eraser } from 'lucide-react'
import dayjs from 'dayjs'
import { api, wsUrl } from '../api/client'
import type { TaskLog } from '../api/types'
import { brand } from '../theme'

interface Props {
  taskId: number
  hosts: { id: number; name: string }[]
}

const colorOf = (level: string) => {
  switch (level) {
    case 'error':
      return '\x1b[91m'
    case 'warn':
      return '\x1b[93m'
    case 'debug':
      return '\x1b[90m'
    default:
      return '\x1b[0m'
  }
}

export default function LogConsole({ taskId, hosts }: Props) {
  const containerRef = useRef<HTMLDivElement>(null)
  const termRef = useRef<Terminal | null>(null)
  const fitRef = useRef<FitAddon | null>(null)
  const socketRef = useRef<WebSocket | null>(null)
  const allLogsRef = useRef<TaskLog[]>([])
  const bufferRef = useRef<string[]>([])
  const autoRef = useRef(true)
  const filterRef = useRef<number | undefined>(undefined)
  const hostsRef = useRef(hosts)
  hostsRef.current = hosts

  const [autoScroll, setAutoScroll] = useState(true)
  const [filterHost, setFilterHost] = useState<number | undefined>(undefined)
  const [connected, setConnected] = useState(false)
  const [lineCount, setLineCount] = useState(0)

  const hostName = useCallback(
    (id: number) => hostsRef.current.find((h) => h.id === id)?.name ?? (id ? `#${id}` : 'platform'),
    [],
  )

  // 将单条日志写入终端（不做筛选，筛选由调用方负责）
  const appendToTerm = useCallback(
    (log: TaskLog) => {
      const term = termRef.current
      if (!term) return
      const ts = dayjs(log.ts).format('HH:mm:ss.SSS')
      const prefix = `\x1b[90m${ts}\x1b[0m \x1b[36m[${hostName(log.hostId)}]\x1b[0m `
      const text = `${prefix}${colorOf(log.level)}${log.line}\x1b[0m`
      term.writeln(text)
      bufferRef.current.push(`${ts} [${hostName(log.hostId)}] ${log.line}`)
      if (autoRef.current) term.scrollToBottom()
      setLineCount((n) => n + 1)
    },
    [hostName],
  )

  const write = useCallback(
    (log: TaskLog) => {
      allLogsRef.current.push(log)
      if (filterRef.current && log.hostId !== filterRef.current) return
      appendToTerm(log)
    },
    [appendToTerm],
  )

  useEffect(() => {
    autoRef.current = autoScroll
  }, [autoScroll])

  // 切换主机筛选时，用已缓存的全部日志重绘终端，使历史日志也立即生效
  useEffect(() => {
    filterRef.current = filterHost
    termRef.current?.clear()
    bufferRef.current = []
    setLineCount(0)
    for (const log of allLogsRef.current) {
      if (filterRef.current && log.hostId !== filterRef.current) continue
      appendToTerm(log)
    }
  }, [filterHost, appendToTerm])

  useEffect(() => {
    if (!containerRef.current) return
    const term = new Terminal({
      convertEol: true,
      fontSize: 12,
      fontFamily: '"Fira Code", ui-monospace, Consolas, monospace',
      theme: {
        background: '#0B1220',
        foreground: '#E2E8F0',
        cursor: '#38BDF8',
      },
      scrollback: 20000,
      disableStdin: true,
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(containerRef.current)
    termRef.current = term
    fitRef.current = fit

    const refit = () => {
      try {
        fit.fit()
        if (autoRef.current) term.scrollToBottom()
      } catch {
        /* 容器尚未布局完成时忽略 */
      }
    }

    // 字体加载完成后再测量，否则行高偏小会多算一行
    const rafId = requestAnimationFrame(refit)
    if (document.fonts?.ready) {
      document.fonts.ready.then(refit).catch(() => undefined)
    }

    // 面板折叠/展开、窗口缩放都会改变容器尺寸
    const observer = new ResizeObserver(() => refit())
    observer.observe(containerRef.current)

    return () => {
      cancelAnimationFrame(rafId)
      observer.disconnect()
      term.dispose()
      termRef.current = null
    }
  }, [])

  useEffect(() => {
    let cancelled = false
    allLogsRef.current = []
    bufferRef.current = []
    termRef.current?.clear()
    setLineCount(0)

    const start = async () => {
      let afterSeq = 0
      try {
        const res = await api.get<{ items: TaskLog[]; maxSeq: number }>(`/tasks/${taskId}/logs`, {
          params: { limit: 500 },
        })
        if (cancelled) return
        res.data.items.forEach((log) => write(log))
        afterSeq = res.data.maxSeq
      } catch {
        /* 历史日志失败不阻塞实时流 */
      }

      const connect = (retry: number) => {
        if (cancelled) return
        const ws = new WebSocket(wsUrl(taskId, afterSeq))
        socketRef.current = ws
        ws.onopen = () => setConnected(true)
        ws.onclose = () => {
          setConnected(false)
          if (!cancelled && retry > 0) {
            setTimeout(() => connect(retry - 1), 2000)
          }
        }
        ws.onerror = () => setConnected(false)
        ws.onmessage = (event) => {
          try {
            const frame = JSON.parse(event.data)
            if (frame.type === 'log' && frame.data) {
              write({
                id: 0,
                taskId,
                stepExecId: frame.data.stepExecId ?? 0,
                hostId: frame.data.hostId ?? 0,
                seq: frame.seq,
                ts: frame.ts,
                level: frame.data.level ?? 'info',
                stream: frame.data.stream ?? 'stdout',
                line: frame.data.line ?? '',
              })
            }
          } catch {
            /* 忽略无法解析的帧 */
          }
        }
      }
      connect(3)
    }

    start()

    return () => {
      cancelled = true
      socketRef.current?.close()
      socketRef.current = null
    }
  }, [taskId, write])

  const download = () => {
    const content = bufferRef.current.join('\n')
    const blob = new Blob([content], { type: 'text/plain;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `task-${taskId}-logs.txt`
    a.click()
    URL.revokeObjectURL(url)
  }

  return (
    <div className="panel overflow-hidden">
      <div
        className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
        style={{ borderBottom: `1px solid ${brand.border}` }}
      >
        <Space size={8}>
          <span className="text-[12px] font-medium" style={{ color: brand.text }}>
            执行日志
          </span>
          <Tag
            bordered={false}
            color={connected ? 'green' : 'default'}
            style={{ fontSize: 11, marginInlineEnd: 0 }}
          >
            {connected ? '已连接' : '未连接'}
          </Tag>
          <span className="mono text-[11px]" style={{ color: '#94A3B8' }}>
            {lineCount} 行
          </span>
        </Space>
        <Space size={8}>
          <Select
            allowClear
            size="small"
            placeholder="全部主机"
            style={{ width: 150 }}
            value={filterHost}
            onChange={setFilterHost}
            options={hosts.map((h) => ({ value: h.id, label: h.name }))}
          />
          <span className="flex items-center gap-1 text-[12px]" style={{ color: brand.textMuted }}>
            <Switch size="small" checked={autoScroll} onChange={setAutoScroll} />
            自动跟随
          </span>
          <Button
            size="small"
            icon={<Eraser size={13} />}
            onClick={() => {
              termRef.current?.clear()
              allLogsRef.current = []
              bufferRef.current = []
              setLineCount(0)
            }}
          >
            清屏
          </Button>
          <Button size="small" icon={<Download size={13} />} onClick={download}>
            下载
          </Button>
        </Space>
      </div>
      <div
        ref={containerRef}
        className="log-console thin-scroll"
        style={{ background: '#0B1220', height: 360 }}
      />
    </div>
  )
}
