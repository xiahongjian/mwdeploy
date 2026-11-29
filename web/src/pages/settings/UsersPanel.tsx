import { useCallback, useEffect, useState } from 'react'
import {
  App as AntdApp,
  Button,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Tooltip,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { KeyRound, Pencil, Plus, Power, PowerOff } from 'lucide-react'
import dayjs from 'dayjs'
import { api, errorText } from '../../api/client'
import type { Page, User } from '../../api/types'
import { useAuth } from '../../auth/AuthContext'
import EmptyState from '../../components/EmptyState'
import { brand } from '../../theme'

const roleOptions = [
  { value: 'admin', label: '管理员（全部权限）' },
  { value: 'operator', label: '运维（部署与主机）' },
  { value: 'viewer', label: '只读' },
]

const roleLabel = (role: string) =>
  role === 'admin' ? '管理员' : role === 'operator' ? '运维' : '只读'

export default function UsersPanel() {
  const { message } = AntdApp.useApp()
  const { user: current } = useAuth()

  const [users, setUsers] = useState<User[]>([])
  const [loading, setLoading] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  const [createOpen, setCreateOpen] = useState(false)
  const [editTarget, setEditTarget] = useState<User | null>(null)
  const [resetTarget, setResetTarget] = useState<User | null>(null)

  const [createForm] = Form.useForm()
  const [editForm] = Form.useForm()
  const [resetForm] = Form.useForm()

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get<Page<User>>('/users')
      setUsers(res.data.items)
    } catch (err) {
      // 非管理员访问会 403，此处保持空列表
      console.error(errorText(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  const createUser = async () => {
    let values
    try {
      values = await createForm.validateFields()
    } catch {
      return
    }
    setSubmitting(true)
    try {
      await api.post('/users', values)
      message.success('用户已创建')
      setCreateOpen(false)
      createForm.resetFields()
      load()
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setSubmitting(false)
    }
  }

  const saveEdit = async () => {
    if (!editTarget) return
    let values
    try {
      values = await editForm.validateFields()
    } catch {
      return
    }
    setSubmitting(true)
    try {
      await api.patch(`/users/${editTarget.id}`, values)
      message.success('用户信息已更新')
      setEditTarget(null)
      load()
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setSubmitting(false)
    }
  }

  const saveReset = async () => {
    if (!resetTarget) return
    let values
    try {
      values = await resetForm.validateFields()
    } catch {
      return
    }
    setSubmitting(true)
    try {
      await api.post(`/users/${resetTarget.id}/password`, {
        newPassword: values.newPassword,
      })
      message.success(`已重置 ${resetTarget.username} 的密码`)
      setResetTarget(null)
      resetForm.resetFields()
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setSubmitting(false)
    }
  }

  const toggleStatus = async (row: User) => {
    const next = row.status === 'active' ? 'disabled' : 'active'
    try {
      await api.patch(`/users/${row.id}`, { status: next })
      message.success(next === 'active' ? '账号已启用' : '账号已禁用，其会话将立即失效')
      load()
    } catch (err) {
      message.error(errorText(err))
    }
  }

  const columns: ColumnsType<User> = [
    {
      title: '用户名',
      dataIndex: 'username',
      width: 150,
      render: (v: string, row) => (
        <span className="flex items-center gap-1">
          <span className="mono text-[13px]">{v}</span>
          {current?.id === row.id && (
            <Tag bordered={false} style={{ fontSize: 10, marginInlineEnd: 0 }}>
              我
            </Tag>
          )}
        </span>
      ),
    },
    { title: '显示名', dataIndex: 'displayName', width: 140 },
    {
      title: '角色',
      dataIndex: 'role',
      width: 100,
      render: (r: string) => (
        <Tag
          bordered={false}
          color={r === 'admin' ? 'red' : r === 'operator' ? 'blue' : 'default'}
          style={{ fontSize: 11 }}
        >
          {roleLabel(r)}
        </Tag>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 90,
      render: (s: string) => (
        <Tag bordered={false} color={s === 'active' ? 'green' : 'default'} style={{ fontSize: 11 }}>
          {s === 'active' ? '已启用' : '已禁用'}
        </Tag>
      ),
    },
    {
      title: '最近登录',
      dataIndex: 'lastLoginAt',
      width: 140,
      render: (v?: string) => (
        <span className="text-[12px]">{v ? dayjs(v).format('MM-DD HH:mm') : '-'}</span>
      ),
    },
    {
      title: '操作',
      width: 150,
      render: (_, row) => {
        const isSelf = current?.id === row.id
        return (
          <Space size={2}>
            <Tooltip title="重置密码">
              <Button
                size="small"
                type="text"
                icon={<KeyRound size={14} />}
                onClick={() => {
                  resetForm.resetFields()
                  setResetTarget(row)
                }}
              />
            </Tooltip>
            <Tooltip title={isSelf ? '不能禁用当前登录账号' : row.status === 'active' ? '禁用账号' : '启用账号'}>
              <Popconfirm
                title={row.status === 'active' ? `禁用 ${row.username}？` : `启用 ${row.username}？`}
                description={
                  row.status === 'active'
                    ? '禁用后该账号无法登录，已登录会话立即失效。'
                    : '启用后该账号可以重新登录。'
                }
                disabled={isSelf}
                onConfirm={() => toggleStatus(row)}
              >
                <Button
                  size="small"
                  type="text"
                  danger={row.status === 'active'}
                  disabled={isSelf}
                  icon={row.status === 'active' ? <PowerOff size={14} /> : <Power size={14} />}
                />
              </Popconfirm>
            </Tooltip>
            <Tooltip title="编辑显示名与角色">
              <Button
                size="small"
                type="text"
                icon={<Pencil size={14} />}
                onClick={() => {
                  editForm.setFieldsValue({
                    displayName: row.displayName,
                    role: row.role,
                  })
                  setEditTarget(row)
                }}
              />
            </Tooltip>
          </Space>
        )
      },
    },
  ]

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center justify-between">
        <span className="text-[12px]" style={{ color: brand.textMuted }}>
          共 {users.length} 个账号；禁用后该账号已登录的会话会在下一次请求时失效。
        </span>
        <Button
          size="small"
          type="primary"
          icon={<Plus size={13} />}
          onClick={() => {
            createForm.resetFields()
            createForm.setFieldsValue({ role: 'operator' })
            setCreateOpen(true)
          }}
        >
          新建用户
        </Button>
      </div>

      <Table<User>
        rowKey="id"
        size="small"
        loading={loading}
        columns={columns}
        dataSource={users}
        pagination={false}
        locale={{
          emptyText: (
            <EmptyState
              title="暂无用户"
              description="除当前账号外，还可以为团队成员创建只读或运维账号。"
            />
          ),
        }}
      />

      <Modal
        title="新建用户"
        open={createOpen}
        onCancel={() => setCreateOpen(false)}
        onOk={createUser}
        okText="创建"
        confirmLoading={submitting}
        width={480}
        destroyOnClose
      >
        <Form form={createForm} layout="vertical" className="mt-3">
          <Form.Item label="用户名" name="username" rules={[{ required: true, min: 3, message: '至少 3 位' }]}>
            <Input placeholder="ops-zhang" />
          </Form.Item>
          <Form.Item label="显示名" name="displayName">
            <Input placeholder="张三" />
          </Form.Item>
          <Form.Item label="角色" name="role" rules={[{ required: true }]}>
            <Select options={roleOptions} />
          </Form.Item>
          <Form.Item label="初始密码" name="password" rules={[{ required: true, min: 8, message: '密码至少 8 位' }]}>
            <Input.Password autoComplete="new-password" />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={`编辑用户 · ${editTarget?.username ?? ''}`}
        open={Boolean(editTarget)}
        onCancel={() => setEditTarget(null)}
        onOk={saveEdit}
        okText="保存"
        confirmLoading={submitting}
        width={460}
        destroyOnClose
      >
        <Form form={editForm} layout="vertical" className="mt-3">
          <Form.Item label="显示名" name="displayName">
            <Input placeholder="张三" />
          </Form.Item>
          <Form.Item
            label="角色"
            name="role"
            extra={
              current?.id === editTarget?.id ? (
                <span style={{ color: brand.warning }}>不能修改当前登录账号的角色</span>
              ) : undefined
            }
          >
            <Select options={roleOptions} disabled={current?.id === editTarget?.id} />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={`重置密码 · ${resetTarget?.username ?? ''}`}
        open={Boolean(resetTarget)}
        onCancel={() => setResetTarget(null)}
        onOk={saveReset}
        okText="重置"
        confirmLoading={submitting}
        width={440}
        destroyOnClose
      >
        <div
          className="mt-2 rounded-md px-3 py-2 text-[12px]"
          style={{ background: '#FFFBEB', color: brand.warning }}
        >
          重置后请通过安全渠道把新密码告知用户，原密码将立即失效。
        </div>
        <Form form={resetForm} layout="vertical" className="mt-3">
          <Form.Item
            label="新密码"
            name="newPassword"
            rules={[{ required: true, min: 8, message: '密码至少 8 位' }]}
          >
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Form.Item
            label="确认新密码"
            name="confirm"
            dependencies={['newPassword']}
            rules={[
              { required: true, message: '请再次输入新密码' },
              ({ getFieldValue }) => ({
                validator(_, value) {
                  if (!value || getFieldValue('newPassword') === value) {
                    return Promise.resolve()
                  }
                  return Promise.reject(new Error('两次输入的密码不一致'))
                },
              }),
            ]}
          >
            <Input.Password autoComplete="new-password" />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  )
}
