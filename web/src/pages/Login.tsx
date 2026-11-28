import { useState } from 'react'
import { Button, Form, Input, App as AntdApp } from 'antd'
import { useNavigate } from 'react-router-dom'
import { Boxes, Server, ShieldCheck, Terminal } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import { errorText } from '../api/client'
import { brand } from '../theme'

const highlights = [
  { icon: <Boxes size={16} />, title: '插件即部署包', desc: '新增中间件只需投放一个声明式目录，平台零改动' },
  { icon: <Server size={16} />, title: 'Agentless 执行', desc: 'SSH 直连目标机，无需预装任何 Agent' },
  { icon: <Terminal size={16} />, title: '实时可观测', desc: '阶段、步骤、逐主机日志实时推送，断线可补拉' },
]

export default function Login() {
  const { login } = useAuth()
  const navigate = useNavigate()
  const { message } = AntdApp.useApp()
  const [loading, setLoading] = useState(false)

  const onFinish = async (values: { username: string; password: string }) => {
    setLoading(true)
    try {
      await login(values.username, values.password)
      navigate('/', { replace: true })
    } catch (err) {
      message.error(errorText(err))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="flex min-h-screen">
      <div
        className="relative hidden w-1/2 flex-col justify-between overflow-hidden p-12 lg:flex"
        style={{
          background: 'linear-gradient(145deg, #0F172A 0%, #172554 55%, #1E40AF 100%)',
        }}
      >
        <div
          className="pointer-events-none absolute"
          style={{
            width: 520,
            height: 520,
            right: -160,
            top: -120,
            borderRadius: '50%',
            background: 'radial-gradient(circle, rgba(59,130,246,0.28) 0%, rgba(15,23,42,0) 70%)',
          }}
        />
        <div>
          <div className="flex items-center gap-3">
            <div
              className="flex h-10 w-10 items-center justify-center rounded-lg"
              style={{ background: brand.primary }}
            >
              <ShieldCheck size={22} color="#fff" />
            </div>
            <div>
              <div className="text-lg font-semibold text-white">MWDeploy</div>
              <div className="text-[12px]" style={{ color: '#93C5FD' }}>
                Middleware Deployment Platform
              </div>
            </div>
          </div>

          <h1 className="mt-16 max-w-md text-[32px] font-semibold leading-tight text-white">
            把中间件部署
            <br />
            变成一次可复现的执行
          </h1>
          <p className="mt-4 max-w-md text-[14px] leading-6" style={{ color: '#BFDBFE' }}>
            系统基线、安装、配置、集群组建、健康校验，七个阶段在同一套流水线上完成。
            每个步骤都可幂等重跑，失败可从断点续跑。
          </p>
        </div>

        <div className="flex flex-col gap-4">
          {highlights.map((h) => (
            <div key={h.title} className="flex items-start gap-3">
              <div
                className="mt-0.5 flex h-7 w-7 flex-none items-center justify-center rounded-md"
                style={{ background: 'rgba(59,130,246,0.18)', color: '#93C5FD' }}
              >
                {h.icon}
              </div>
              <div>
                <div className="text-[13px] font-medium text-white">{h.title}</div>
                <div className="text-[12px]" style={{ color: '#94A3B8' }}>
                  {h.desc}
                </div>
              </div>
            </div>
          ))}
        </div>

        <div className="mono text-[11px]" style={{ color: '#475569' }}>
          MySQL · Redis · Nginx · RabbitMQ · Elasticsearch
        </div>
      </div>

      <div className="flex w-full items-center justify-center bg-white p-6 lg:w-1/2">
        <div className="w-full max-w-[360px]">
          <div className="mb-8">
            <h2 className="m-0 text-[22px] font-semibold" style={{ color: brand.text }}>
              登录控制台
            </h2>
            <p className="mt-2 text-[13px]" style={{ color: brand.textMuted }}>
              使用平台账号登录；首次启动的管理员凭据见服务端启动日志。
            </p>
          </div>

          <Form layout="vertical" onFinish={onFinish} requiredMark={false} size="large">
            <Form.Item
              label="用户名"
              name="username"
              rules={[{ required: true, message: '请输入用户名' }]}
            >
              <Input placeholder="admin" autoComplete="username" />
            </Form.Item>
            <Form.Item
              label="密码"
              name="password"
              rules={[{ required: true, message: '请输入密码' }]}
            >
              <Input.Password placeholder="••••••••" autoComplete="current-password" />
            </Form.Item>
            <Button type="primary" htmlType="submit" block loading={loading} size="large">
              登录
            </Button>
          </Form>

          <div className="mt-8 rounded-md border p-3 text-[12px]" style={{ borderColor: brand.border, color: brand.textMuted }}>
            提示：默认配置下服务监听 <span className="mono">:8080</span>，开发模式前端通过
            <span className="mono"> /api </span>代理访问后端。
          </div>
        </div>
      </div>
    </div>
  )
}
