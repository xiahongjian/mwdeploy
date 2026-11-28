import { useCallback, useEffect, useState } from 'react'
import {
  App as AntdApp,
  Button,
  Card,
  Descriptions,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  Tabs,
  Tag,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { KeyRound, Plus, Trash2, UserPlus } from 'lucide-react'
import dayjs from 'dayjs'
import { api, errorText } from '../api/client'
import type { Credential, Page, SystemInfo, User } from '../api/types'
import EmptyState from '../components/EmptyState'
import { brand } from '../theme'

export default function Settings() {
  const { message } = AntdApp.useApp()
  const [credForm] = Form.useForm()
  const [userForm] = Form.useForm()

  const [credentials, setCredentials] = useState<Credential[]>([])
  const [users, setUsers] = useState<User[]>([])
  const [info, setInfo] = useState<SystemInfo | null>(null)
  const [credOpen, setCredOpen] = useState(false)
  const [userOpen, setUserOpen] = useState(false)
  const [credType, setCredType] = useState<'password' | 'ssh_key'>('password')

  const loadCredentials = useCallback(async () => {
    try {
      const res = await api.get<Page<Credential>>('/credentials')
      setCredentials(res.data.items)
    } catch (err) {
      message.error(errorText(err))
    }
  }, [message])

  const loadUsers = useCallback(async () => {
    try {
      const res = await api.get<Page<User>>('/users')
      setUsers(res.data.items)
    } catch {
      // 非管理员不可见，忽略
    }
  }, [])

  useEffect(() => {
    loadCredentials()
    loadUsers()
    api
      .get<SystemInfo>('/system/info')
      .then((res) => setInfo(res.data))
      .catch(() => undefined)
  }, [loadCredentials, loadUsers])

  const createCredential = async () => {
    try {
      const values = await credForm.validateFields()
      await api.post('/credentials', values)
      message.success('凭据已创建')
      setCredOpen(false)
      credForm.resetFields()
      loadCredentials()
    } catch (err) {
      if (err && typeof err === 'object' && 'errorFields' in err) return
      message.error(errorText(err))
    }
  }

  const deleteCredential = async (id: number) => {
    try {
      await api.delete(`/credentials/${id}`)
      message.success('凭据已删除')
      loadCredentials()
    } catch (err) {
      message.error(errorText(err))
    }
  }

  const createUser = async () => {
    try {
      const values = await userForm.validateFields()
      await api.post('/users', values)
      message.success('用户已创建')
      setUserOpen(false)
      userForm.resetFields()
      loadUsers()
    } catch (err) {
      if (err && typeof err === 'object' && 'errorFields' in err) return
      message.error(errorText(err))
    }
  }

  const credColumns: ColumnsType<Credential> = [
    { title: '名称', dataIndex: 'name', width: 180 },
    {
      title: '类型',
      dataIndex: 'type',
      width: 120,
      render: (t: string) => (
        <Tag bordered={false} style={{ fontSize: 11 }}>
          {t === 'password' ? '密码' : 'SSH 私钥'}
        </Tag>
      ),
    },
    { title: '用户名', dataIndex: 'username', width: 140 },
    {
      title: '指纹',
      dataIndex: 'fingerprint',
      render: (v?: string) => <span className="mono text-[11px]">{v || '-'}</span>,
    },
    {
      title: '创建时间',
      dataIndex: 'createdAt',
      width: 160,
      render: (v: string) => <span className="text-[12px]">{dayjs(v).format('YYYY-MM-DD HH:mm')}</span>,
    },
    {
      title: '操作',
      width: 80,
      render: (_, row) => (
        <Popconfirm title="确认删除该凭据？" onConfirm={() => deleteCredential(row.id)}>
          <Button size="small" type="link" danger icon={<Trash2 size={13} />} />
        </Popconfirm>
      ),
    },
  ]

  const userColumns: ColumnsType<User> = [
    { title: '用户名', dataIndex: 'username', width: 160 },
    { title: '显示名', dataIndex: 'displayName', width: 160 },
    {
      title: '角色',
      dataIndex: 'role',
      width: 120,
      render: (r: string) => (
        <Tag bordered={false} color={r === 'admin' ? 'red' : r === 'operator' ? 'blue' : 'default'} style={{ fontSize: 11 }}>
          {r === 'admin' ? '管理员' : r === 'operator' ? '运维' : '只读'}
        </Tag>
      ),
    },
    { title: '状态', dataIndex: 'status', width: 90 },
    {
      title: '最近登录',
      dataIndex: 'lastLoginAt',
      render: (v?: string) => <span className="text-[12px]">{v ? dayjs(v).format('MM-DD HH:mm') : '-'}</span>,
    },
  ]

  return (
    <div className="flex flex-col gap-4">
      <Tabs
        items={[
          {
            key: 'credentials',
            label: '凭据管理',
            children: (
              <Card
                size="small"
                styles={{ body: { padding: 0 } }}
                title={
                  <span className="flex items-center gap-2 text-[13px]">
                    <KeyRound size={14} /> 连接凭据
                  </span>
                }
                extra={
                  <Button
                    size="small"
                    type="primary"
                    icon={<Plus size={13} />}
                    onClick={() => {
                      credForm.resetFields()
                      setCredType('password')
                      setCredOpen(true)
                    }}
                  >
                    新建凭据
                  </Button>
                }
              >
                <Table<Credential>
                  rowKey="id"
                  size="small"
                  columns={credColumns}
                  dataSource={credentials}
                  pagination={false}
                  locale={{
                    emptyText: (
                      <EmptyState
                        title="还没有连接凭据"
                        description="凭据用于 SSH 连接目标主机，密码与私钥使用 AES-256-GCM 加密存储，接口不会回显。"
                      />
                    ),
                  }}
                />
              </Card>
            ),
          },
          {
            key: 'users',
            label: '用户与权限',
            children: (
              <Card
                size="small"
                styles={{ body: { padding: 0 } }}
                title={
                  <span className="flex items-center gap-2 text-[13px]">
                    <UserPlus size={14} /> 平台用户
                  </span>
                }
                extra={
                  <Button
                    size="small"
                    type="primary"
                    icon={<Plus size={13} />}
                    onClick={() => {
                      userForm.resetFields()
                      setUserOpen(true)
                    }}
                  >
                    新建用户
                  </Button>
                }
              >
                <Table<User>
                  rowKey="id"
                  size="small"
                  columns={userColumns}
                  dataSource={users}
                  pagination={false}
                  locale={{ emptyText: <EmptyState title="暂无用户" description="除当前账号外，还可以为团队成员创建只读或运维账号。" /> }}
                />
              </Card>
            ),
          },
          {
            key: 'system',
            label: '系统信息',
            children: (
              <Card size="small">
                <Descriptions
                  column={2}
                  size="small"
                  items={[
                    { key: 'version', label: '平台版本', children: info?.version ?? '-' },
                    { key: 'db', label: '数据库', children: info?.database ?? '-' },
                    { key: 'executor', label: '执行器模式', children: info?.executor ?? '-' },
                    { key: 'uptime', label: '运行时长', children: info?.uptime ?? '-' },
                    { key: 'plugins', label: '插件目录', children: <span className="mono text-[12px]">{info?.pluginsDir ?? '-'}</span> },
                    { key: 'started', label: '启动时间', children: info?.startedAt ? dayjs(info.startedAt).format('YYYY-MM-DD HH:mm:ss') : '-' },
                  ]}
                />
                <div className="mt-3 rounded-md p-3 text-[12px]" style={{ background: '#F8FAFC', color: brand.textMuted }}>
                  安全提示：凭据主密钥保存在 <span className="mono">master.key</span> 或环境变量
                  <span className="mono"> MWDEPLOY_MASTER_KEY</span> 中，请单独备份；丢失后已存凭据无法解密。
                </div>
              </Card>
            ),
          },
        ]}
      />

      <Modal
        title="新建连接凭据"
        open={credOpen}
        onCancel={() => setCredOpen(false)}
        onOk={createCredential}
        okText="创建"
        width={560}
        destroyOnClose
      >
        <Form form={credForm} layout="vertical" className="mt-3">
          <div className="grid grid-cols-2 gap-x-4">
            <Form.Item label="名称" name="name" rules={[{ required: true, message: '请输入名称' }]}>
              <Input placeholder="prod-root" />
            </Form.Item>
            <Form.Item label="认证方式" name="type" rules={[{ required: true }]} initialValue="password">
              <Select
                onChange={(v) => setCredType(v)}
                options={[
                  { value: 'password', label: '密码' },
                  { value: 'ssh_key', label: 'SSH 私钥' },
                ]}
              />
            </Form.Item>
          </div>
          <Form.Item label="登录用户名" name="username" rules={[{ required: true, message: '请输入用户名' }]}>
            <Input placeholder="root" />
          </Form.Item>
          {credType === 'password' ? (
            <Form.Item label="登录密码" name="secret" rules={[{ required: true, message: '请输入密码' }]}>
              <Input.Password placeholder="••••••••" />
            </Form.Item>
          ) : (
            <>
              <Form.Item label="私钥内容" name="secret" rules={[{ required: true, message: '请粘贴私钥' }]}>
                <Input.TextArea rows={5} className="mono" placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" />
              </Form.Item>
              <Form.Item label="私钥口令（可选）" name="passphrase">
                <Input.Password />
              </Form.Item>
            </>
          )}
          <Form.Item label="sudo 密码（可选）" name="sudoPassword" extra="仅当 sudo 需要密码时填写">
            <Input.Password />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title="新建平台用户"
        open={userOpen}
        onCancel={() => setUserOpen(false)}
        onOk={createUser}
        okText="创建"
        width={480}
        destroyOnClose
      >
        <Form form={userForm} layout="vertical" className="mt-3">
          <Form.Item label="用户名" name="username" rules={[{ required: true, message: '请输入用户名' }]}>
            <Input placeholder="ops-zhang" />
          </Form.Item>
          <Form.Item label="显示名" name="displayName">
            <Input placeholder="张三" />
          </Form.Item>
          <Form.Item label="角色" name="role" rules={[{ required: true }]} initialValue="operator">
            <Select
              options={[
                { value: 'admin', label: '管理员（全部权限）' },
                { value: 'operator', label: '运维（部署与主机）' },
                { value: 'viewer', label: '只读' },
              ]}
            />
          </Form.Item>
          <Form.Item
            label="初始密码"
            name="password"
            rules={[{ required: true, min: 8, message: '密码至少 8 位' }]}
          >
            <Input.Password />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  )
}
