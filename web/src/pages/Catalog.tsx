import { useEffect, useMemo, useState } from 'react'
import { Button, Card, Col, Empty, Input, Row, Tag, Tooltip } from 'antd'
import { useNavigate } from 'react-router-dom'
import {
  Boxes,
  Database,
  Globe,
  HardDrive,
  MessageSquare,
  Search,
  Server,
  Zap,
} from 'lucide-react'
import { api, errorText } from '../api/client'
import type { Page, PluginGroup } from '../api/types'
import StatusBadge from '../components/StatusBadge'
import { brand } from '../theme'

const categoryMeta: Record<string, { label: string; color: string; icon: JSX.Element }> = {
  database: { label: '数据库', color: '#1E40AF', icon: <Database size={18} /> },
  cache: { label: '缓存', color: '#B91C1C', icon: <Zap size={18} /> },
  message: { label: '消息队列', color: '#B45309', icon: <MessageSquare size={18} /> },
  web: { label: 'Web / 代理', color: '#15803D', icon: <Globe size={18} /> },
  search: { label: '搜索', color: '#7C3AED', icon: <Search size={18} /> },
  storage: { label: '存储', color: '#0F766E', icon: <HardDrive size={18} /> },
  other: { label: '其他', color: '#475569', icon: <Boxes size={18} /> },
}

export default function Catalog() {
  const navigate = useNavigate()
  const [plugins, setPlugins] = useState<PluginGroup[]>([])
  const [keyword, setKeyword] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api
      .get<Page<PluginGroup>>('/plugins')
      .then((res) => setPlugins(res.data.items))
      .catch((err) => setError(errorText(err)))
      .finally(() => setLoading(false))
  }, [])

  const filtered = useMemo(() => {
    const kw = keyword.trim().toLowerCase()
    if (!kw) return plugins
    return plugins.filter(
      (p) =>
        p.name.includes(kw) ||
        p.displayName.toLowerCase().includes(kw) ||
        p.description.toLowerCase().includes(kw),
    )
  }, [plugins, keyword])

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="text-[13px]" style={{ color: brand.textMuted }}>
            平台不内置任何中间件逻辑，以下能力全部由插件包提供。选择一个中间件开始部署。
          </div>
        </div>
        <Input.Search
          allowClear
          placeholder="搜索中间件"
          style={{ width: 240 }}
          onChange={(e) => setKeyword(e.target.value)}
        />
      </div>

      {error && <Card size="small">{error}</Card>}

      {!loading && filtered.length === 0 && (
        <Card size="small">
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description="插件目录中没有可用插件，请检查插件路径或运行 plugin validate"
          />
        </Card>
      )}

      <Row gutter={[16, 16]}>
        {filtered.map((plugin) => {
          const latest = plugin.versions[0]
          const meta = categoryMeta[plugin.category] ?? categoryMeta.other
          const available = latest?.status === 'loaded'
          return (
            <Col xs={24} md={12} xl={8} key={plugin.name}>
              <Card
                size="small"
                className="h-full transition-shadow hover:shadow-sm"
                styles={{ body: { padding: 18 } }}
              >
                <div className="flex items-start gap-3">
                  <div
                    className="flex h-10 w-10 flex-none items-center justify-center rounded-lg"
                    style={{ background: `${meta.color}14`, color: meta.color }}
                  >
                    {meta.icon}
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="text-[15px] font-semibold" style={{ color: brand.text }}>
                        {plugin.displayName}
                      </span>
                      <Tag bordered={false} style={{ fontSize: 11 }}>
                        {meta.label}
                      </Tag>
                      {!available && <StatusBadge status={latest?.status ?? 'invalid'} />}
                    </div>
                    <div className="mt-1 line-clamp-2 text-[12px] leading-5" style={{ color: brand.textMuted }}>
                      {plugin.description || '暂无描述'}
                    </div>
                  </div>
                </div>

                <div className="mt-3 flex flex-wrap gap-1">
                  {latest?.topologies.map((t) => (
                    <Tag key={t.name} bordered={false} color="blue" style={{ fontSize: 11 }}>
                      {t.displayName} · {t.nodeMin === t.nodeMax ? `${t.nodeMin} 节点` : `${t.nodeMin}-${t.nodeMax} 节点`}
                    </Tag>
                  ))}
                </div>

                <div className="mt-3 flex items-center justify-between">
                  <span className="mono text-[11px]" style={{ color: '#94A3B8' }}>
                    v{latest?.version} · 软件 {latest?.softwareVersions.join(' / ')}
                  </span>
                  <Tooltip title={available ? '' : '插件当前不可用，请到插件管理查看校验结果'}>
                    <Button
                      type="primary"
                      size="small"
                      disabled={!available}
                      icon={<Server size={13} />}
                      onClick={() =>
                        navigate(
                          `/clusters/new?plugin=${plugin.name}&version=${latest.version}&topology=${latest.topologies[0]?.name ?? ''}`,
                        )
                      }
                    >
                      部署
                    </Button>
                  </Tooltip>
                </div>
              </Card>
            </Col>
          )
        })}
      </Row>
    </div>
  )
}
