import { useEffect, useMemo, useRef, useState } from 'react'
import {
  Alert,
  App as AntdApp,
  Button,
  Card,
  Col,
  Form,
  Input,
  Row,
  Select,
  Space,
  Steps,
  Table,
  Tag,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { CheckCircle2, Server } from 'lucide-react'
import { api, errorText } from '../api/client'
import type {
  ClusterDetail as ClusterDetailType,
  Host,
  Page,
  PlanSummary,
  PluginGroup,
  RoleVO,
  TopologyVO,
} from '../api/types'
import SchemaForm, { type ParamSchema } from '../components/SchemaForm'
import PlanPreview from '../components/PlanPreview'
import StatusBadge from '../components/StatusBadge'
import { brand } from '../theme'

interface Assignment {
  role: RoleVO
  hosts: Host[]
}

function computeAssignments(roles: RoleVO[], hosts: Host[]): Assignment[] {
  const dedicated = roles.filter((r) => r.assign !== 'colocated')
  const quota: Record<string, number> = {}
  let total = 0
  dedicated.forEach((r) => {
    quota[r.name] = r.min
    total += r.min
  })
  while (total < hosts.length) {
    let progress = false
    for (const r of dedicated) {
      if (total >= hosts.length) break
      if (quota[r.name] < r.max) {
        quota[r.name] += 1
        total += 1
        progress = true
      }
    }
    if (!progress) break
  }
  let cursor = 0
  return dedicated.map((r) => {
    const count = quota[r.name] ?? 0
    const assigned = hosts.slice(cursor, cursor + count)
    cursor += count
    return { role: r, hosts: assigned }
  })
}

export default function ClusterCreate() {
  const navigate = useNavigate()
  const [search] = useSearchParams()
  const { id: editParam } = useParams()
  const editId = Number(editParam ?? 0)
  // 修改参数与创建复用同一套向导：/clusters/:id/edit 进入编辑模式
  const isEdit = Number.isInteger(editId) && editId > 0
  const { message } = AntdApp.useApp()
  const [form] = Form.useForm()
  const [paramForm] = Form.useForm()

  const [plugins, setPlugins] = useState<PluginGroup[]>([])
  const [hosts, setHosts] = useState<Host[]>([])
  const [step, setStep] = useState(0)
  const [name, setName] = useState('')
  const [pluginName, setPluginName] = useState(search.get('plugin') ?? '')
  const [version, setVersion] = useState(search.get('version') ?? '')
  const [topology, setTopology] = useState(search.get('topology') ?? '')
  const [software, setSoftware] = useState('')
  const [selectedHosts, setSelectedHosts] = useState<number[]>([])
  const [schema, setSchema] = useState<ParamSchema | null>(null)
  const [preview, setPreview] = useState<PlanSummary | null>(null)
  const [issues, setIssues] = useState<{ path: string; message: string; severity: string }[]>([])
  const [submitting, setSubmitting] = useState(false)
  // 参数表单在确认页会被卸载，这里保留一份快照用于最终提交
  const [paramsSnapshot, setParamsSnapshot] = useState<Record<string, unknown>>({})
  // 编辑模式：实例已保存的参数，schema 加载完成后一次性回填到表单
  const [savedParams, setSavedParams] = useState<Record<string, unknown> | null>(null)
  const prefilled = useRef(false)

  useEffect(() => {
    api
      .get<Page<PluginGroup>>('/plugins')
      .then((res) => {
        setPlugins(res.data.items)
        if (!isEdit && !pluginName && res.data.items.length > 0) {
          const first = res.data.items[0]
          setPluginName(first.name)
          setVersion(first.latestVersion)
          setTopology(first.versions[0]?.topologies[0]?.name ?? '')
        }
      })
      .catch((err) => message.error(errorText(err)))
    api
      .get<Page<Host>>('/hosts', { params: { pageSize: 100 } })
      // 编辑模式下实例可能在用的主机已下线，仍要展示出来，避免节点数校验误判
      .then((res) => setHosts(isEdit ? res.data.items : res.data.items.filter((h) => !h.disabled)))
      .catch((err) => message.error(errorText(err)))
  }, [message, pluginName, isEdit])

  // 编辑模式先把实例已选好的中间件、拓扑、主机与参数读出来，向导首屏即为原值
  useEffect(() => {
    if (!isEdit) return
    let canceled = false
    const load = async () => {
      try {
        const res = await api.get<ClusterDetailType>(`/clusters/${editId}`)
        if (canceled) return
        const { cluster, nodes, params } = res.data
        let initialParams = params ?? {}
        try {
          // 编辑页要能看到已填写的密码：单独解密敏感字段；无权限或解密失败时退回掩码
          const revealed = await api.get<{ params: Record<string, unknown> }>(
            `/clusters/${editId}/params/reveal`,
          )
          if (canceled) return
          initialParams = { ...initialParams, ...(revealed.data.params ?? {}) }
        } catch {
          /* 保留掩码，输入框按“已设置则留空表示不修改”处理 */
        }
        setName(cluster.name)
        setPluginName(cluster.pluginName)
        setVersion(cluster.pluginVersion)
        setTopology(cluster.topology)
        setSoftware(cluster.softwareVersion)
        setSelectedHosts([...nodes].sort((a, b) => a.nodeIndex - b.nodeIndex).map((n) => n.hostId))
        setSavedParams(initialParams)
      } catch (err) {
        message.error(errorText(err))
      }
    }
    void load()
    return () => {
      canceled = true
    }
  }, [editId, isEdit, message])

  const plugin = useMemo(() => plugins.find((p) => p.name === pluginName), [plugins, pluginName])
  const pluginVersion = useMemo(
    () => plugin?.versions.find((v) => v.version === version) ?? plugin?.versions[0],
    [plugin, version],
  )
  const topo = useMemo(
    () => pluginVersion?.topologies.find((t) => t.name === topology) ?? pluginVersion?.topologies[0],
    [pluginVersion, topology],
  )

  useEffect(() => {
    if (pluginVersion && !software) {
      setSoftware(pluginVersion.defaultSoftware || pluginVersion.softwareVersions[0] || '')
    }
  }, [pluginVersion, software])

  useEffect(() => {
    if (!pluginName || !version) return
    api
      .get<ParamSchema>(`/plugins/${pluginName}/${version}/params-schema`)
      .then((res) => setSchema(res.data))
      .catch((err) => message.error(errorText(err)))
  }, [pluginName, version, message])

  // 参数定义就绪后把实例已保存的参数灌入表单；只回填一次，避免返回上一步时覆盖用户的改动
  useEffect(() => {
    if (!isEdit || !schema || !savedParams || prefilled.current) return
    paramForm.setFieldsValue(savedParams)
    prefilled.current = true
  }, [isEdit, schema, savedParams, paramForm])

  const chosenHosts = useMemo(
    () => selectedHosts.map((id) => hosts.find((h) => h.id === id)).filter(Boolean) as Host[],
    [selectedHosts, hosts],
  )
  const assignments = useMemo(
    () => (topo ? computeAssignments(topo.roles, chosenHosts) : []),
    [topo, chosenHosts],
  )

  const nodeCountError = (() => {
    if (!topo) return null
    if (chosenHosts.length < topo.nodeMin) return `该拓扑至少需要 ${topo.nodeMin} 台主机`
    if (chosenHosts.length > topo.nodeMax) return `该拓扑最多支持 ${topo.nodeMax} 台主机`
    return null
  })()

  const hostColumns: ColumnsType<Host> = [
    { title: '名称', dataIndex: 'name', width: 160 },
    {
      title: 'IP',
      dataIndex: 'ip',
      width: 140,
      render: (v: string) => <span className="mono text-[12px]">{v}</span>,
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (s: string) => <StatusBadge status={s} />,
    },
    {
      title: '规格',
      width: 110,
      render: (_, row) =>
        row.facts ? (
          <span className="mono text-[12px]">
            {row.facts.cpuCores}C / {Math.round(row.facts.memTotalMB / 1024)}G
          </span>
        ) : (
          '-'
        ),
    },
    {
      title: '系统',
      width: 180,
      render: (_, row) => <span className="text-[12px]">{row.facts?.os.prettyName ?? '-'}</span>,
    },
  ]

  // 参数表单只在第 3 步挂载，确认页已卸载；getFieldsValue(true) 从 store 取未注册字段的值，
  // 快照用于兜底（例如表单被意外重建）。
  const collectParams = (): Record<string, unknown> => {
    const fromStore = paramForm.getFieldsValue(true) as Record<string, unknown>
    if (Object.keys(fromStore).length > 0) {
      return fromStore
    }
    return paramsSnapshot
  }

  const buildPayload = (dryRun: boolean) => ({
    name: name.trim(),
    pluginName,
    pluginVersion: version,
    topology: topology,
    softwareVersion: software,
    hostIds: selectedHosts,
    params: collectParams(),
    dryRun,
  })

  // 编辑模式只提交参数：中间件、拓扑、软件版本与主机在实例创建后不可变更
  const buildUpdatePayload = (dryRun: boolean) => ({
    params: collectParams(),
    dryRun,
  })

  // 实例名重复校验放在第一步，避免用户走到最后一步才发现重名
  const checkNameAvailable = async (value: string): Promise<boolean> => {
    if (!value) {
      message.warning('请填写实例名称')
      return false
    }
    try {
      const res = await api.post<{ available: boolean; reason?: string }>('/clusters/check-name', {
        name: value,
      })
      if (!res.data.available) {
        message.error(res.data.reason ?? '实例名称已存在，请换一个')
        return false
      }
      return true
    } catch (err) {
      message.error(errorText(err))
      return false
    }
  }

  const goNext = async () => {
    if (step === 0) {
      // 编辑模式下这些选项来自已建实例且不可修改，无需再做重名校验
      if (!isEdit) {
        if (!name.trim()) {
          message.warning('请填写实例名称')
          return
        }
        if (!(await checkNameAvailable(name.trim()))) {
          return
        }
        if (!topo) {
          message.warning('请选择拓扑')
          return
        }
      }
    }
    if (step === 1) {
      // 编辑模式主机不可变更，节点数是否合法交给服务端校验
      if (!isEdit && nodeCountError) {
        message.warning(nodeCountError)
        return
      }
    }
    if (step === 2) {
      try {
        await paramForm.validateFields()
      } catch {
        message.warning('请检查参数表单')
        return
      }
      // 先固化参数快照，确认页即使卸载表单也能拿到完整值
      setParamsSnapshot(paramForm.getFieldsValue(true) as Record<string, unknown>)
      // 进入确认页前先做一次服务端校验
      try {
        const res = isEdit
          ? await api.patch(`/clusters/${editId}`, buildUpdatePayload(true))
          : await api.post('/clusters', buildPayload(true))
        setPreview(res.data.plan as PlanSummary)
        setIssues(res.data.issues ?? [])
      } catch (err) {
        message.error(errorText(err))
        return
      }
    }
    setStep((s) => Math.min(3, s + 1))
  }

  const submit = async () => {
    const params = collectParams()
    if (Object.keys(params).length === 0) {
      message.error('参数未取到，请返回上一步重新填写后再提交')
      return
    }
    setSubmitting(true)
    try {
      if (isEdit) {
        await api.patch(`/clusters/${editId}`, { params, dryRun: false })
        message.success('参数已更新，重新部署后生效')
        navigate(`/clusters/${editId}`)
        return
      }
      const res = await api.post('/clusters', buildPayload(false))
      const id = res.data?.cluster?.cluster?.id
      message.success('实例已创建')
      if (id) {
        navigate(`/clusters/${id}`)
      } else {
        navigate('/clusters')
      }
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <Card size="small" styles={{ body: { padding: '16px 24px' } }}>
        <Steps
          current={step}
          size="small"
          items={[
            { title: '选择中间件' },
            { title: '分配主机' },
            { title: '配置参数' },
            { title: '确认变更' },
          ]}
        />
      </Card>

      {step === 0 && (
        <Card size="small" title="第一步 · 选择中间件与拓扑">
          {isEdit && (
            <Alert
              type="info"
              showIcon
              className="mb-4"
              message="修改实例参数"
              description="中间件、插件版本、软件版本、拓扑与主机在实例创建后不可变更；已按实例现状回填，请在「配置参数」步骤调整参数。"
            />
          )}
          <Form layout="vertical" form={form}>
            <Row gutter={16}>
              <Col xs={24} md={8}>
                <Form.Item label="实例名称" required>
                  <Input
                    value={name}
                    disabled={isEdit}
                    onChange={(e) => setName(e.target.value)}
                    onBlur={() => {
                      if (isEdit) return
                      const v = name.trim()
                      if (v) void checkNameAvailable(v)
                    }}
                    placeholder="prod-redis"
                  />
                </Form.Item>
              </Col>
              <Col xs={24} md={8}>
                <Form.Item label="中间件">
                  <Select
                    value={pluginName}
                    disabled={isEdit}
                    onChange={(v) => {
                      setPluginName(v)
                      const p = plugins.find((x) => x.name === v)
                      setVersion(p?.latestVersion ?? '')
                      setTopology(p?.versions[0]?.topologies[0]?.name ?? '')
                      setSoftware('')
                    }}
                    options={plugins.map((p) => ({ value: p.name, label: p.displayName }))}
                  />
                </Form.Item>
              </Col>
              <Col xs={24} md={4}>
                <Form.Item label="插件版本">
                  <Select
                    value={version}
                    disabled={isEdit}
                    onChange={setVersion}
                    options={(plugin?.versions ?? []).map((v) => ({ value: v.version, label: v.version }))}
                  />
                </Form.Item>
              </Col>
              <Col xs={24} md={4}>
                <Form.Item label="软件版本">
                  <Select
                    value={software}
                    disabled={isEdit}
                    onChange={setSoftware}
                    options={(pluginVersion?.softwareVersions ?? []).map((v) => ({ value: v, label: v }))}
                  />
                </Form.Item>
              </Col>
            </Row>
          </Form>

          <div className="mt-2 grid grid-cols-1 gap-3 md:grid-cols-2">
            {(pluginVersion?.topologies ?? []).map((t: TopologyVO) => {
              const active = t.name === topology
              return (
                <div
                  key={t.name}
                  className="rounded-lg border p-4 transition-colors"
                  style={{
                    cursor: isEdit ? 'not-allowed' : 'pointer',
                    opacity: isEdit && !active ? 0.6 : 1,
                    borderColor: active ? brand.primary : brand.border,
                    background: active ? '#EFF6FF' : '#fff',
                  }}
                  onClick={() => {
                    if (!isEdit) setTopology(t.name)
                  }}
                >
                  <div className="flex items-center justify-between">
                    <span className="text-[14px] font-medium" style={{ color: brand.text }}>
                      {t.displayName}
                    </span>
                    {active && <CheckCircle2 size={16} color={brand.primary} />}
                  </div>
                  <div className="mt-1 text-[12px]" style={{ color: brand.textMuted }}>
                    {t.description || '无描述'}
                  </div>
                  <div className="mt-2 flex flex-wrap gap-1">
                    <Tag bordered={false} style={{ fontSize: 11 }}>
                      {t.nodeMin === t.nodeMax ? `${t.nodeMin} 节点` : `${t.nodeMin}-${t.nodeMax} 节点`}
                    </Tag>
                    {t.roles.map((r) => (
                      <Tag key={r.name} bordered={false} style={{ fontSize: 11 }}>
                        {r.displayName}
                        {r.assign === 'colocated' ? '（共置）' : ''}
                      </Tag>
                    ))}
                  </div>
                </div>
              )
            })}
          </div>
        </Card>
      )}

      {step === 1 && (
        <Card
          size="small"
          title="第二步 · 选择主机"
          extra={
            <span className="text-[12px]" style={{ color: nodeCountError ? brand.danger : brand.textMuted }}>
              {nodeCountError ?? `已选择 ${chosenHosts.length} 台`}
            </span>
          }
        >
          {hosts.length === 0 ? (
            <Alert
              type="info"
              showIcon
              message="还没有可用主机"
              description="请先在「主机」页面登记目标主机并完成探测。"
              action={
                <Button size="small" onClick={() => navigate('/hosts')}>
                  去添加
                </Button>
              }
            />
          ) : (
            <Table<Host>
              rowKey="id"
              size="small"
              columns={hostColumns}
              dataSource={hosts}
              pagination={false}
              scroll={{ y: 320 }}
              rowSelection={{
                selectedRowKeys: selectedHosts,
                onChange: (keys) => setSelectedHosts(keys as number[]),
                getCheckboxProps: () => ({ disabled: isEdit }),
              }}
            />
          )}

          {assignments.length > 0 && (
            <div className="mt-4">
              <div className="mb-2 text-[12px] font-medium" style={{ color: brand.text }}>
                自动分配结果（按选择顺序）
              </div>
              <div className="flex flex-col gap-2">
                {assignments.map((a) => (
                  <div key={a.role.name} className="flex items-center gap-2">
                    <Tag bordered={false} color="blue" style={{ minWidth: 96, textAlign: 'center' }}>
                      {a.role.displayName}
                    </Tag>
                    <span className="text-[12px]" style={{ color: brand.textMuted }}>
                      {a.hosts.length > 0
                        ? a.hosts.map((h) => `${h.name}(${h.ip})`).join('、')
                        : '未分配'}
                    </span>
                  </div>
                ))}
                {topo?.roles
                  .filter((r) => r.assign === 'colocated')
                  .map((r) => (
                    <div key={r.name} className="flex items-center gap-2">
                      <Tag bordered={false} style={{ minWidth: 96, textAlign: 'center' }}>
                        {r.displayName}
                      </Tag>
                      <span className="text-[12px]" style={{ color: '#94A3B8' }}>
                        与上方节点共置，不额外占用主机
                      </span>
                    </div>
                  ))}
              </div>
            </div>
          )}
        </Card>
      )}

      {step === 2 && (
        <Card size="small" title="第三步 · 配置参数">
          {schema ? (
            <Form form={paramForm} layout="vertical">
              <SchemaForm
                schema={schema}
                form={paramForm}
                topology={topology}
                maskSecrets={isEdit}
              />
            </Form>
          ) : (
            <span className="text-[12px]">正在加载参数定义…</span>
          )}
        </Card>
      )}

      {step === 3 && (
        <div className="flex flex-col gap-4">
          <Card size="small" title="第四步 · 确认变更">
            <div className="mb-3 grid grid-cols-2 gap-3 md:grid-cols-4">
              <div>
                <div className="text-[11px]" style={{ color: brand.textMuted }}>
                  实例名称
                </div>
                <div className="text-[13px] font-medium">{name}</div>
              </div>
              <div>
                <div className="text-[11px]" style={{ color: brand.textMuted }}>
                  中间件
                </div>
                <div className="text-[13px]">
                  {pluginName} v{software}
                </div>
              </div>
              <div>
                <div className="text-[11px]" style={{ color: brand.textMuted }}>
                  拓扑
                </div>
                <div className="text-[13px]">{topo?.displayName}</div>
              </div>
              <div>
                <div className="text-[11px]" style={{ color: brand.textMuted }}>
                  主机
                </div>
                <div className="text-[13px]">{chosenHosts.map((h) => h.name).join('、')}</div>
              </div>
            </div>
            {issues.filter((i) => i.severity === 'error').length > 0 && (
              <Alert
                type="error"
                showIcon
                className="mb-3"
                message="计划校验未通过"
                description={
                  <ul className="m-0 pl-4">
                    {issues
                      .filter((i) => i.severity === 'error')
                      .map((i) => (
                        <li key={i.path + i.message}>{i.message}</li>
                      ))}
                  </ul>
                }
              />
            )}
            {issues.filter((i) => i.severity === 'warning').length > 0 && (
              <Alert
                type="warning"
                showIcon
                className="mb-3"
                message="请注意以下提示"
                description={
                  <ul className="m-0 pl-4">
                    {issues
                      .filter((i) => i.severity === 'warning')
                      .slice(0, 5)
                      .map((i) => (
                        <li key={i.path + i.message}>{i.message}</li>
                      ))}
                  </ul>
                }
              />
            )}
            <PlanPreview plan={preview ?? undefined} />
          </Card>
        </div>
      )}

      <Card size="small" styles={{ body: { padding: 12 } }}>
        <div className="flex items-center justify-between">
          <Button disabled={step === 0} onClick={() => setStep((s) => Math.max(0, s - 1))}>
            上一步
          </Button>
          <Space>
            <Button onClick={() => navigate(isEdit ? `/clusters/${editId}` : '/catalog')}>取消</Button>
            {step < 3 ? (
              <Button type="primary" onClick={goNext} disabled={!isEdit && step === 1 && !!nodeCountError}>
                下一步
              </Button>
            ) : (
              <Button type="primary" loading={submitting} onClick={submit} icon={<Server size={14} />}>
                {isEdit ? '保存参数' : '创建实例'}
              </Button>
            )}
          </Space>
        </div>
      </Card>
    </div>
  )
}
