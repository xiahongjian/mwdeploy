import { useCallback, useEffect, useState } from 'react'
import { App as AntdApp, Button, Card, Space, Table, Tag } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { RefreshCw } from 'lucide-react'
import dayjs from 'dayjs'
import { api, errorText } from '../api/client'
import type { Page, PluginGroup, PluginIssue, PluginVersion } from '../api/types'
import StatusBadge from '../components/StatusBadge'
import EmptyState from '../components/EmptyState'
import { brand } from '../theme'

interface Row extends PluginVersion {
  pluginName: string
  displayName: string
  category: string
}

export default function Plugins() {
  const { message } = AntdApp.useApp()
  const [rows, setRows] = useState<Row[]>([])
  const [loading, setLoading] = useState(false)
  const [reloading, setReloading] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get<Page<PluginGroup>>('/plugins')
      const flat: Row[] = []
      res.data.items.forEach((g) => {
        g.versions.forEach((v) => {
          flat.push({
            ...v,
            pluginName: g.name,
            displayName: g.displayName,
            category: g.category,
          })
        })
      })
      setRows(flat)
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setLoading(false)
    }
  }, [message])

  useEffect(() => {
    load()
  }, [load])

  const reload = async () => {
    setReloading(true)
    try {
      await api.post('/plugins/reload')
      message.success('插件目录已重新扫描')
      load()
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setReloading(false)
    }
  }

  const columns: ColumnsType<Row> = [
    {
      title: '插件',
      width: 200,
      render: (_, row) => (
        <div className="leading-tight">
          <div className="text-[13px] font-medium">{row.displayName}</div>
          <div className="mono text-[11px]" style={{ color: '#94A3B8' }}>
            {row.pluginName}@{row.version}
          </div>
        </div>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 120,
      render: (s: string) => <StatusBadge status={s} />,
    },
    {
      title: '来源',
      dataIndex: 'source',
      width: 90,
      render: (s: string) => (
        <Tag
          bordered={false}
          color={s === 'builtin' ? 'geekblue' : 'default'}
          style={{ fontSize: 11 }}
        >
          {s === 'builtin' ? '内置' : '外部'}
        </Tag>
      ),
    },
    {
      title: '契约版本',
      dataIndex: 'apiVersion',
      width: 180,
      render: (v: string) => <span className="mono text-[11px]">{v}</span>,
    },
    {
      title: '软件版本',
      dataIndex: 'softwareVersions',
      render: (list: string[]) => (
        <span className="flex flex-wrap gap-1">
          {list.map((v) => (
            <Tag key={v} bordered={false} style={{ fontSize: 11 }}>
              {v}
            </Tag>
          ))}
        </span>
      ),
    },
    {
      title: '拓扑',
      width: 220,
      render: (_, row) => (
        <span className="flex flex-wrap gap-1">
          {row.topologies.map((t) => (
            <Tag key={t.name} bordered={false} color="blue" style={{ fontSize: 11 }}>
              {t.displayName}
            </Tag>
          ))}
        </span>
      ),
    },
    {
      title: '问题',
      width: 90,
      render: (_, row) => {
        const issues = row.issues ?? []
        if (issues.length === 0) {
          return <span style={{ color: '#94A3B8' }}>无</span>
        }
        return (
          <span
            style={{
              color: issues.some((i) => i.severity === 'error') ? brand.danger : brand.warning,
            }}
          >
            {issues.length}
          </span>
        )
      },
    },
    {
      title: '加载时间',
      dataIndex: 'loadedAt',
      width: 150,
      render: (v: string) => <span className="text-[12px]">{dayjs(v).format('MM-DD HH:mm:ss')}</span>,
    },
  ]

  return (
    <div className="flex flex-col gap-4">
      <Card size="small" styles={{ body: { padding: 16 } }}>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="text-[12px]" style={{ color: brand.textMuted }}>
            插件目录中的每个子目录都是一个部署包；修改文件后平台会自动热加载，也可手动重新扫描。
          </div>
          <Space>
            <Button icon={<RefreshCw size={14} />} loading={reloading} onClick={reload}>
              重新扫描
            </Button>
          </Space>
        </div>
      </Card>

      <Card size="small" styles={{ body: { padding: 0 } }}>
        <Table<Row>
          rowKey={(r) => `${r.pluginName}@${r.version}`}
          size="small"
          loading={loading}
          columns={columns}
          dataSource={rows}
          pagination={false}
          expandable={{
            rowExpandable: (row) => (row.issues ?? []).length > 0,
            expandedRowRender: (row) => (
              <div className="flex flex-col gap-1">
                {(row.issues ?? []).map((i: PluginIssue, idx: number) => (
                  <div key={idx} className="text-[12px]">
                    <span
                      className="mono mr-2"
                      style={{ color: i.severity === 'error' ? brand.danger : brand.warning }}
                    >
                      [{i.severity}]
                    </span>
                    <span className="mono mr-2" style={{ color: '#64748B' }}>
                      {i.path}
                    </span>
                    {i.message}
                  </div>
                ))}
              </div>
            ),
          }}
          locale={{
            emptyText: (
              <EmptyState
                title="插件目录为空"
                description="把部署包放到配置的插件目录（默认 examples/plugins）后点击「重新扫描」。"
              />
            ),
          }}
        />
      </Card>
    </div>
  )
}
