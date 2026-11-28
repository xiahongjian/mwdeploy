import { useCallback, useEffect, useState } from 'react'
import {
  App as AntdApp,
  Button,
  Card,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Tooltip,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import type { MenuProps } from 'antd'
import { useNavigate } from 'react-router-dom'
import { Plus, RefreshCw, Server, Trash2 } from 'lucide-react'
import dayjs from 'dayjs'
import { api, errorText } from '../api/client'
import type { Credential, Host, Page, ProbeResult } from '../api/types'
import StatusBadge from '../components/StatusBadge'
import EmptyState from '../components/EmptyState'
import { brand } from '../theme'

interface HostFormValues {
  name: string
  ip: string
  sshPort: number
  sshUser: string
  credentialId: number
  sudoMode: string
  knownHostsPolicy: string
  labelsText?: string
  note?: string
}

function parseLabels(text?: string): Record<string, string> {
  const out: Record<string, string> = {}
  if (!text) return out
  text.split(',').forEach((pair) => {
    const idx = pair.indexOf('=')
    if (idx > 0) {
      const k = pair.slice(0, idx).trim()
      const v = pair.slice(idx + 1).trim()
      if (k) out[k] = v
    }
  })
  return out
}

function labelsToText(labels: Record<string, string>): string {
  return Object.entries(labels ?? {})
    .map(([k, v]) => `${k}=${v}`)
    .join(',')
}

export default function Hosts() {
  const navigate = useNavigate()
  const { message } = AntdApp.useApp()
  const [form] = Form.useForm<HostFormValues>()

  const [items, setItems] = useState<Host[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [keyword, setKeyword] = useState('')
  const [status, setStatus] = useState<string | undefined>()
  const [loading, setLoading] = useState(false)
  const [credentials, setCredentials] = useState<Credential[]>([])

  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<Host | null>(null)
  const [probing, setProbing] = useState<number | null>(null)
  const [selected, setSelected] = useState<number[]>([])

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get<Page<Host>>('/hosts', {
        params: { page, pageSize, keyword: keyword || undefined, status },
      })
      setItems(res.data.items)
      setTotal(res.data.total)
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setLoading(false)
    }
  }, [page, pageSize, keyword, status, message])

  const loadCredentials = useCallback(async () => {
    try {
      const res = await api.get<Page<Credential>>('/credentials')
      setCredentials(res.data.items)
    } catch (err) {
      console.error(errorText(err))
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  useEffect(() => {
    loadCredentials()
  }, [loadCredentials])

  const openCreate = () => {
    setEditing(null)
    form.resetFields()
    form.setFieldsValue({
      sshPort: 22,
      sshUser: 'root',
      sudoMode: 'nopasswd',
      knownHostsPolicy: 'tofu',
    })
    setModalOpen(true)
  }

  const openEdit = (host: Host) => {
    setEditing(host)
    form.setFieldsValue({
      name: host.name,
      ip: host.ip,
      sshPort: host.sshPort,
      sshUser: host.sshUser,
      credentialId: host.credentialId,
      sudoMode: host.sudoMode,
      knownHostsPolicy: host.knownHostsPolicy,
      labelsText: labelsToText(host.labels),
      note: host.note,
    })
    setModalOpen(true)
  }

  const submit = async () => {
    const values = await form.validateFields()
    const payload = {
      name: values.name,
      ip: values.ip,
      sshPort: values.sshPort,
      sshUser: values.sshUser,
      credentialId: values.credentialId,
      sudoMode: values.sudoMode,
      knownHostsPolicy: values.knownHostsPolicy,
      labels: parseLabels(values.labelsText),
      note: values.note,
    }
    try {
      if (editing) {
        await api.patch(`/hosts/${editing.id}`, payload)
        message.success('主机已更新')
      } else {
        const res = await api.post<Host>('/hosts', payload)
        message.success('主机已创建，正在探测连通性')
        probe(res.data.id, true)
      }
      setModalOpen(false)
      load()
    } catch (err) {
      message.error(errorText(err))
    }
  }

  const probe = async (id: number, silent = false) => {
    setProbing(id)
    try {
      const res = await api.post<ProbeResult>(`/hosts/${id}/probe`)
      if (!silent) {
        message.success(
          `探测成功：${res.data.facts.os.prettyName || res.data.facts.os.id} · ${res.data.facts.cpuCores} 核 / ${res.data.facts.memTotalMB}MB`,
        )
      }
      if (res.data.warnings.length > 0 && !silent) {
        message.warning(res.data.warnings[0])
      }
      load()
    } catch (err) {
      message.error(errorText(err))
      load()
    } finally {
      setProbing(null)
    }
  }

  const batchProbe = async () => {
    if (selected.length === 0) return
    try {
      await api.post('/hosts/batch-probe', { hostIds: selected })
      message.success(`已发起 ${selected.length} 台主机的探测`)
      setTimeout(load, 1200)
    } catch (err) {
      message.error(errorText(err))
    }
  }

  const remove = async (id: number) => {
    try {
      await api.delete(`/hosts/${id}`)
      message.success('主机已删除')
      load()
    } catch (err) {
      message.error(errorText(err))
    }
  }

  const columns: ColumnsType<Host> = [
    {
      title: '名称',
      dataIndex: 'name',
      width: 170,
      render: (name: string, row) => (
        <div className="leading-tight">
          <a className="text-[13px] font-medium" onClick={() => openEdit(row)}>
            {name}
          </a>
          {row.hostname && (
            <div className="mono text-[11px]" style={{ color: '#94A3B8' }}>
              {row.hostname}
            </div>
          )}
        </div>
      ),
    },
    {
      title: 'IP',
      dataIndex: 'ip',
      width: 140,
      render: (ip: string, row) => (
        <span className="mono text-[12px]">
          {ip}:{row.sshPort}
        </span>
      ),
    },
    { title: 'SSH 用户', dataIndex: 'sshUser', width: 100 },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (s: string, row) => (
        <Tooltip title={row.lastError}>
          <span>
            <StatusBadge status={s} />
          </span>
        </Tooltip>
      ),
    },
    {
      title: '操作系统',
      width: 190,
      render: (_, row) =>
        row.facts ? (
          <span className="text-[12px]">{row.facts.os.prettyName || row.facts.os.id}</span>
        ) : (
          <span style={{ color: '#94A3B8' }}>未采集</span>
        ),
    },
    {
      title: '规格',
      width: 130,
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
      title: '标签',
      dataIndex: 'labels',
      render: (labels: Record<string, string>) => (
        <span className="flex flex-wrap gap-1">
          {Object.entries(labels ?? {}).map(([k, v]) => (
            <Tag key={k} bordered={false} style={{ marginInlineEnd: 0, fontSize: 11 }}>
              {k}={v}
            </Tag>
          ))}
        </span>
      ),
    },
    {
      title: '最后探测',
      dataIndex: 'lastProbeAt',
      width: 130,
      render: (v?: string) => (
        <span className="text-[12px]">{v ? dayjs(v).format('MM-DD HH:mm') : '-'}</span>
      ),
    },
    {
      title: '操作',
      width: 150,
      fixed: 'right',
      render: (_, row) => (
        <Space size={4}>
          <Button
            size="small"
            type="link"
            loading={probing === row.id}
            onClick={() => probe(row.id)}
          >
            探测
          </Button>
          <Popconfirm title="确认删除该主机？" onConfirm={() => remove(row.id)}>
            <Button size="small" type="link" danger icon={<Trash2 size={13} />} />
          </Popconfirm>
        </Space>
      ),
    },
  ]

  const rowSelection: MenuProps['items'] = []

  return (
    <div className="flex flex-col gap-4">
      <Card size="small" styles={{ body: { padding: 16 } }}>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <Input.Search
              allowClear
              placeholder="搜索名称 / IP / 主机名"
              style={{ width: 260 }}
              onSearch={(v) => {
                setPage(1)
                setKeyword(v)
              }}
            />
            <Select
              allowClear
              placeholder="状态"
              style={{ width: 130 }}
              value={status}
              onChange={(v) => {
                setPage(1)
                setStatus(v)
              }}
              options={[
                { value: 'reachable', label: '可达' },
                { value: 'unreachable', label: '不可达' },
                { value: 'unknown', label: '未探测' },
              ]}
            />
          </div>
          <Space>
            {selected.length > 0 && (
              <Button icon={<RefreshCw size={14} />} onClick={batchProbe}>
                批量探测（{selected.length}）
              </Button>
            )}
            <Button type="primary" icon={<Plus size={14} />} onClick={openCreate}>
              添加主机
            </Button>
          </Space>
        </div>
      </Card>

      <Card size="small" styles={{ body: { padding: 0 } }}>
        <Table<Host>
          rowKey="id"
          size="small"
          loading={loading}
          columns={columns}
          dataSource={items}
          scroll={{ x: 1180 }}
          rowSelection={{
            selectedRowKeys: selected,
            onChange: (keys) => setSelected(keys as number[]),
          }}
          pagination={{
            current: page,
            pageSize,
            total,
            showSizeChanger: true,
            showTotal: (t) => `共 ${t} 台`,
            onChange: (p, ps) => {
              setPage(p)
              setPageSize(ps)
            },
          }}
          locale={{
            emptyText: (
              <EmptyState
                icon={<Server size={22} />}
                title="还没有登记主机"
                description="先创建连接凭据，再登记目标主机；平台会在部署前自动采集系统信息。"
                action={
                  <Space>
                    <Button type="primary" onClick={openCreate}>
                      添加主机
                    </Button>
                    <Button onClick={() => navigate('/settings')}>管理凭据</Button>
                  </Space>
                }
              />
            ),
          }}
        />
      </Card>

      <Modal
        title={editing ? `编辑主机 · ${editing.name}` : '添加主机'}
        open={modalOpen}
        onCancel={() => setModalOpen(false)}
        onOk={submit}
        okText="保存"
        width={560}
        destroyOnClose
      >
        <Form form={form} layout="vertical" className="mt-4">
          <div className="grid grid-cols-2 gap-x-4">
            <Form.Item label="名称" name="name" rules={[{ required: true, message: '请输入名称' }]}>
              <Input placeholder="redis-01" />
            </Form.Item>
            <Form.Item
              label="IP 地址"
              name="ip"
              rules={[
                { required: true, message: '请输入 IP' },
                {
                  pattern: /^(\d{1,3}\.){3}\d{1,3}$/,
                  message: '请输入合法的 IPv4 地址',
                },
              ]}
            >
              <Input placeholder="10.0.0.11" className="mono" />
            </Form.Item>
            <Form.Item label="SSH 端口" name="sshPort" rules={[{ required: true }]}>
              <InputNumber min={1} max={65535} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item label="SSH 用户" name="sshUser" rules={[{ required: true }]}>
              <Input />
            </Form.Item>
          </div>

          <Form.Item
            label="连接凭据"
            name="credentialId"
            rules={[{ required: true, message: '请选择凭据' }]}
            extra={
              credentials.length === 0 ? (
                <span style={{ color: brand.warning }}>
                  还没有凭据，请先到「系统设置 → 凭据管理」创建。
                </span>
              ) : undefined
            }
          >
            <Select
              placeholder="选择凭据"
              options={credentials.map((c) => ({
                value: c.id,
                label: `${c.name}（${c.type === 'password' ? '密码' : 'SSH 私钥'} / ${c.username}）`,
              }))}
            />
          </Form.Item>

          <div className="grid grid-cols-2 gap-x-4">
            <Form.Item label="sudo 模式" name="sudoMode">
              <Select
                options={[
                  { value: 'nopasswd', label: 'sudo -n（免密）' },
                  { value: 'password', label: 'sudo -S（使用密码）' },
                  { value: 'root', label: '直接使用 root' },
                ]}
              />
            </Form.Item>
            <Form.Item label="主机密钥策略" name="knownHostsPolicy">
              <Select
                options={[
                  { value: 'tofu', label: 'TOFU（首次记录）' },
                  { value: 'strict', label: '严格（必须已记录）' },
                  { value: 'insecure', label: '不校验（仅测试）' },
                ]}
              />
            </Form.Item>
          </div>

          <Form.Item label="标签" name="labelsText" extra="格式：env=prod,idc=bj-a">
            <Input placeholder="env=lab,idc=bj-a" />
          </Form.Item>
          <Form.Item label="备注" name="note">
            <Input.TextArea rows={2} placeholder="用途、负责人等" />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  )
}
