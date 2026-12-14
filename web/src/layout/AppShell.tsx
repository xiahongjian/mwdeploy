import { useEffect, useState } from 'react'
import { Layout, Menu, Dropdown, Avatar, Tag } from 'antd'
import {
  Boxes,
  Database,
  KeyRound,
  LayoutDashboard,
  ListChecks,
  LogOut,
  Package,
  Server,
  Settings,
  ShieldCheck,
} from 'lucide-react'
import { Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import ChangePasswordModal from '../components/ChangePasswordModal'
import ErrorBoundary from '../components/ErrorBoundary'
import { brand } from '../theme'

const { Sider, Header, Content } = Layout

const navItems = [
  { key: '/', label: '概览', icon: <LayoutDashboard size={16} /> },
  { key: '/hosts', label: '主机', icon: <Server size={16} /> },
  { key: '/catalog', label: '中间件目录', icon: <Boxes size={16} /> },
  { key: '/clusters', label: '部署实例', icon: <Database size={16} /> },
  { key: '/tasks', label: '任务', icon: <ListChecks size={16} /> },
  { key: '/plugins', label: '插件管理', icon: <Package size={16} /> },
  { key: '/settings', label: '系统设置', icon: <Settings size={16} /> },
]

const titleMap: Record<string, string> = {
  '/': '概览',
  '/hosts': '主机管理',
  '/catalog': '中间件目录',
  '/clusters': '部署实例',
  '/clusters/new': '创建部署',
  '/tasks': '任务中心',
  '/plugins': '插件管理',
  '/settings': '系统设置',
}

function resolveTitle(pathname: string): string {
  if (titleMap[pathname]) return titleMap[pathname]
  if (/^\/clusters\/\d+\/edit$/.test(pathname)) return '修改参数'
  if (pathname.startsWith('/clusters/')) return '实例详情'
  if (pathname.startsWith('/tasks/')) return '任务详情'
  return 'MWDeploy'
}

export default function AppShell() {
  const { user, logout } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()
  const [collapsed, setCollapsed] = useState(false)
  const [passwordOpen, setPasswordOpen] = useState(false)

  useEffect(() => {
    const seg = '/' + (location.pathname.split('/')[1] ?? '')
    if (seg === '/' && location.pathname !== '/') {
      document.title = 'MWDeploy'
      return
    }
  }, [location.pathname])

  const selected = (() => {
    const p = location.pathname
    if (p === '/') return ['/']
    const found = navItems.find((i) => i.key !== '/' && p.startsWith(i.key))
    return found ? [found.key] : ['/']
  })()

  return (
    <Layout className="min-h-screen">
      <Sider
        width={220}
        collapsedWidth={64}
        collapsible
        collapsed={collapsed}
        onCollapse={setCollapsed}
        style={{ background: brand.sider }}
      >
        <div className="flex h-14 items-center gap-2 px-4" style={{ borderBottom: '1px solid #1E293B' }}>
          <div
            className="flex h-8 w-8 items-center justify-center rounded-md"
            style={{ background: brand.primary }}
          >
            <ShieldCheck size={18} color="#fff" />
          </div>
          {!collapsed && (
            <div className="leading-tight">
              <div className="text-[15px] font-semibold text-white">MWDeploy</div>
              <div className="text-[11px]" style={{ color: '#94A3B8' }}>
                中间件部署平台
              </div>
            </div>
          )}
        </div>
        <Menu
          theme="dark"
          mode="inline"
          selectedKeys={selected}
          items={navItems}
          onClick={({ key }) => navigate(key)}
          style={{ background: brand.sider, borderInlineEnd: 'none', marginTop: 8 }}
        />
        {!collapsed && (
          <div className="absolute bottom-3 left-3 right-3 text-[11px]" style={{ color: '#64748B' }}>
            <div className="flex items-center gap-1">
              <span className="h-1.5 w-1.5 rounded-full" style={{ background: brand.success }} />
              声明式插件 · Agentless
            </div>
          </div>
        )}
      </Sider>

      <Layout>
        <Header
          className="flex items-center justify-between"
          style={{ borderBottom: `1px solid ${brand.border}`, paddingInline: 20 }}
        >
          <div className="flex items-center gap-3">
            <span className="text-[15px] font-semibold" style={{ color: brand.text }}>
              {resolveTitle(location.pathname)}
            </span>
            <Tag color="blue" bordered={false} style={{ fontSize: 11 }}>
              {user?.role === 'admin' ? '管理员' : user?.role === 'operator' ? '运维' : '只读'}
            </Tag>
          </div>
          <Dropdown
            menu={{
              items: [
                {
                  key: 'password',
                  icon: <KeyRound size={14} />,
                  label: '修改密码',
                  onClick: () => setPasswordOpen(true),
                },
                { type: 'divider' as const },
                {
                  key: 'logout',
                  icon: <LogOut size={14} />,
                  label: '退出登录',
                  onClick: () => {
                    logout()
                    navigate('/login')
                  },
                },
              ],
            }}
          >
            <div className="flex cursor-pointer items-center gap-2">
              <Avatar size={28} style={{ background: brand.primary, fontSize: 12 }}>
                {(user?.displayName ?? user?.username ?? 'U').slice(0, 1).toUpperCase()}
              </Avatar>
              <span className="text-[13px]" style={{ color: brand.text }}>
                {user?.displayName ?? user?.username}
              </span>
            </div>
          </Dropdown>
        </Header>

        <Content style={{ padding: 20, background: brand.bg }}>
          <div className="mx-auto w-full" style={{ maxWidth: 1600 }}>
            <ErrorBoundary resetKey={location.pathname}>
              <Outlet />
            </ErrorBoundary>
          </div>
        </Content>
      </Layout>

      <ChangePasswordModal open={passwordOpen} onClose={() => setPasswordOpen(false)} />
    </Layout>
  )
}
