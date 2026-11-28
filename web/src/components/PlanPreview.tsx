import { Alert, Card, Col, Row, Table, Tag } from 'antd'
import { ShieldAlert } from 'lucide-react'
import type { PlanSummary } from '../api/types'
import { brand } from '../theme'

const phaseLabel: Record<string, string> = {
  precheck: '前置校验',
  baseline: '系统基线',
  install: '安装',
  configure: '配置',
  start: '启动',
  cluster: '集群组建',
  verify: '健康校验',
}

export default function PlanPreview({ plan }: { plan?: PlanSummary }) {
  if (!plan) {
    return (
      <Card size="small">
        <span className="text-[12px]" style={{ color: brand.textMuted }}>
          暂无计划预览
        </span>
      </Card>
    )
  }

  const dangerous =
    plan.phases.some((p) => p.name === 'baseline') &&
    ['selinux', 'firewalld'].some((k) =>
      plan.phases
        .find((p) => p.name === 'baseline')
        ?.steps.some((s) => s.stepId.includes(k)),
    )

  return (
    <div className="flex flex-col gap-3">
      <Row gutter={12}>
        <Col span={8}>
          <Card size="small" styles={{ body: { padding: 14 } }}>
            <div className="text-[11px]" style={{ color: brand.textMuted }}>
              节点
            </div>
            <div className="kpi-value text-[20px]">{plan.nodes.length}</div>
          </Card>
        </Col>
        <Col span={8}>
          <Card size="small" styles={{ body: { padding: 14 } }}>
            <div className="text-[11px]" style={{ color: brand.textMuted }}>
              阶段 / 步骤
            </div>
            <div className="kpi-value text-[20px]">
              {plan.phases.length} / {plan.phases.reduce((n, p) => n + p.steps.length, 0)}
            </div>
          </Card>
        </Col>
        <Col span={8}>
          <Card size="small" styles={{ body: { padding: 14 } }}>
            <div className="text-[11px]" style={{ color: brand.textMuted }}>
              开放端口
            </div>
            <div className="mono text-[13px]">
              {plan.ports.map((p) => p.port).join(', ') || '-'}
            </div>
          </Card>
        </Col>
      </Row>

      <Card size="small" title="节点与角色">
        <Table
          rowKey="index"
          size="small"
          pagination={false}
          dataSource={plan.nodes}
          columns={[
            { title: '#', dataIndex: 'index', width: 50 },
            { title: '主机', dataIndex: 'name' },
            { title: 'IP', dataIndex: 'ip', render: (v: string) => <span className="mono text-[12px]">{v}</span> },
            {
              title: '角色',
              dataIndex: 'roles',
              render: (roles: string[]) => (
                <span className="flex flex-wrap gap-1">
                  {roles.map((r) => (
                    <Tag key={r} bordered={false} style={{ fontSize: 11 }}>
                      {r}
                    </Tag>
                  ))}
                </span>
              ),
            },
          ]}
        />
      </Card>

      <Card size="small" title="将执行的阶段">
        <div className="flex flex-col gap-3">
          {plan.phases.map((phase) => (
            <div key={phase.name}>
              <div className="mb-1 flex items-center gap-2">
                <span className="text-[13px] font-medium" style={{ color: brand.text }}>
                  {phaseLabel[phase.name] ?? phase.name}
                </span>
                <span className="text-[11px]" style={{ color: '#94A3B8' }}>
                  {phase.steps.length} 个步骤
                </span>
              </div>
              <div className="flex flex-wrap gap-1">
                {phase.steps.map((s) => (
                  <Tag key={s.stepId} bordered={false} style={{ fontSize: 11, marginInlineEnd: 0 }}>
                    {s.name}
                    {s.targets > 1 && <span style={{ color: '#94A3B8' }}> ×{s.targets}</span>}
                  </Tag>
                ))}
              </div>
            </div>
          ))}
        </div>
      </Card>

      {dangerous && (
        <Alert
          type="warning"
          showIcon
          icon={<ShieldAlert size={16} />}
          message="该计划包含系统级变更"
          description="包含 SELinux / 防火墙 / 内核参数调整，请确认目标主机允许这些变更。部署前建议先备份或打快照。"
        />
      )}
    </div>
  )
}
