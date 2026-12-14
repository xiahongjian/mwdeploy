import { useEffect, useMemo } from 'react'
import { Card, Col, Divider, Form, Input, InputNumber, Row, Select, Switch, Tag } from 'antd'
import type { FormInstance } from 'antd'
import { brand } from '../theme'

export interface ParamProperty {
  type?: string
  title?: string
  description?: string
  default?: unknown
  enum?: unknown[]
  pattern?: string
  minLength?: number
  maxLength?: number
  minimum?: number
  maximum?: number
  items?: ParamProperty
  format?: string
  'x-ui'?: {
    group?: string
    order?: number
    widget?: string
    help?: string
    secret?: boolean
    advanced?: boolean
    visibleWhen?: string
    placeholder?: string
    unit?: string
  }
}

export interface ParamSchema {
  type?: string
  required?: string[]
  properties?: Record<string, ParamProperty>
}

interface Props {
  schema: ParamSchema
  form: FormInstance
  topology: string
  /**
   * 编辑已存在实例时启用：敏感字段回传的是掩码占位值，表单里保留该值以便“保持不变”，
   * 但输入框留空显示，避免点开眼睛看到字面量 ******，也避免用户改动掩码导致密码被改写。
   */
  maskSecrets?: boolean
}

// 后端用该占位值表示“敏感参数保持原值”，与 internal/pkg/redact 的掩码保持一致
const SECRET_MASK = '******'

function evaluate(expr: string | undefined, values: Record<string, unknown>, topology: string): boolean {
  if (!expr) return true
  try {
    const fn = new Function('params', 'cluster', `return (${expr});`)
    return Boolean(fn(values, { topology }))
  } catch {
    return true
  }
}

function widgetOf(key: string, p: ParamProperty): string {
  const ui = p['x-ui'] ?? {}
  if (ui.widget) return ui.widget
  if (ui.secret) return 'password'
  if (p.type === 'boolean') return 'switch'
  if (p.type === 'integer' || p.type === 'number') return 'number'
  if (p.enum) return 'select'
  if (p.type === 'array') return 'tags'
  if (p.format === 'ipv4') return 'ip'
  if (p.pattern && p.pattern.includes('/')) return 'path'
  return 'text'
}

function renderControl(key: string, p: ParamProperty) {
  const widget = widgetOf(key, p)
  const placeholder = p['x-ui']?.placeholder ?? p.default?.toString() ?? ''
  switch (widget) {
    case 'password':
      return <Input.Password placeholder={placeholder || '已设置则留空表示不修改'} autoComplete="new-password" />
    case 'number':
      return (
        <InputNumber
          style={{ width: '100%' }}
          min={p.minimum}
          max={p.maximum}
          placeholder={placeholder}
          addonAfter={p['x-ui']?.unit}
        />
      )
    case 'switch':
      return <Switch />
    case 'select':
      return (
        <Select
          placeholder={placeholder || '请选择'}
          options={(p.enum ?? []).map((v) => ({ value: v as string, label: String(v) }))}
          showSearch
          optionFilterProp="label"
        />
      )
    case 'tags':
      return <Select mode="tags" placeholder="输入后回车添加" tokenSeparators={[',', ' ']} />
    case 'textarea':
      return <Input.TextArea rows={3} placeholder={placeholder} />
    default:
      return <Input placeholder={placeholder} className={widget === 'ip' || widget === 'path' ? 'mono' : undefined} />
  }
}

function secretMaskProps(key: string, p: ParamProperty, maskSecrets?: boolean) {
  if (!maskSecrets || widgetOf(key, p) !== 'password') return {}
  return {
    getValueProps: (value: unknown) => ({
      value: value === SECRET_MASK ? '' : value,
    }),
  }
}

export default function SchemaForm({ schema, form, topology, maskSecrets }: Props) {
  const values = Form.useWatch([], form) as Record<string, unknown> | undefined
  const current = useMemo(() => values ?? {}, [values])

  const groups = useMemo(() => {
    const props = schema.properties ?? {}
    const map = new Map<string, { key: string; order: number; fields: [string, ParamProperty][] }>()
    Object.entries(props).forEach(([key, p]) => {
      const groupKey = p['x-ui']?.group ?? 'basic'
      const order = p['x-ui']?.order ?? 999
      if (!map.has(groupKey)) {
        map.set(groupKey, { key: groupKey, order, fields: [] })
      }
      map.get(groupKey)!.fields.push([key, p])
    })
    const list = Array.from(map.values())
    list.forEach((g) => g.fields.sort((a, b) => (a[1]['x-ui']?.order ?? 999) - (b[1]['x-ui']?.order ?? 999)))
    return list.sort((a, b) => a.order - b.order)
  }, [schema])

  useEffect(() => {
    const initial: Record<string, unknown> = {}
    Object.entries(schema.properties ?? {}).forEach(([key, p]) => {
      if (p.default !== undefined) {
        initial[key] = p.default
      }
    })
    // getFieldsValue 会返回所有已注册字段（未填时为 undefined），
    // 直接展开会把默认值覆盖成 undefined，这里只保留真正有值的输入。
    const existing = form.getFieldsValue() as Record<string, unknown>
    const merged: Record<string, unknown> = { ...initial }
    Object.entries(existing).forEach(([key, value]) => {
      if (value !== undefined && value !== null && value !== '') {
        merged[key] = value
      }
    })
    form.setFieldsValue(merged)
  }, [schema, form])

  const required = new Set(schema.required ?? [])
  const groupTitle: Record<string, string> = {
    basic: '基础配置',
    runtime: '运行参数',
    performance: '性能参数',
    proxy: '反向代理',
    ha: '高可用参数',
    cluster: '集群参数',
    access: '访问控制',
    security: '安全',
    tools: '客户端工具',
  }

  return (
    <div className="flex flex-col gap-4">
      {groups.map((group) => {
        const visible = group.fields.filter(
          ([, p]) => evaluate(p['x-ui']?.visibleWhen, current, topology),
        )
        if (visible.length === 0) return null
        const normal = visible.filter(([, p]) => !p['x-ui']?.advanced)
        const advanced = visible.filter(([, p]) => p['x-ui']?.advanced)
        return (
          <Card
            key={group.key}
            size="small"
            title={
              <span className="text-[13px]">
                {groupTitle[group.key] ?? group.key}
                <Tag bordered={false} className="ml-2" style={{ fontSize: 11 }}>
                  {visible.length}
                </Tag>
              </span>
            }
            styles={{ body: { paddingBottom: 4 } }}
          >
            <Row gutter={16}>
              {normal.map(([key, p]) => (
                <Col xs={24} md={12} key={key}>
                  <Form.Item
                    name={key}
                    label={
                      <span className="text-[12px]">
                        {p.title ?? key}
                        {required.has(key) && p.default === undefined && (
                          <span style={{ color: brand.danger }}> *</span>
                        )}
                        {required.has(key) && p.default !== undefined && (
                          <span style={{ color: '#94A3B8', marginLeft: 4, fontSize: 11 }}>
                            默认 {String(p.default)}
                          </span>
                        )}
                      </span>
                    }
                    // 有默认值的必填项交给后端回落默认值，不在前端拦截
                    rules={buildRules(key, p, required.has(key) && p.default === undefined)}
                    extra={
                      (p['x-ui']?.help || p.description) && (
                        <span className="text-[11px]" style={{ color: '#64748B' }}>
                          {p['x-ui']?.help || p.description}
                        </span>
                      )
                    }
                    valuePropName={p.type === 'boolean' ? 'checked' : 'value'}
                    {...secretMaskProps(key, p, maskSecrets)}
                  >
                    {renderControl(key, p)}
                  </Form.Item>
                </Col>
              ))}
            </Row>
            {advanced.length > 0 && (
              <>
                <Divider plain style={{ margin: '4px 0 12px' }}>
                  <span className="text-[11px]" style={{ color: '#94A3B8' }}>
                    高级选项
                  </span>
                </Divider>
                <Row gutter={16}>
                  {advanced.map(([key, p]) => (
                    <Col xs={24} md={12} key={key}>
                      <Form.Item
                        name={key}
                        label={<span className="text-[12px]">{p.title ?? key}</span>}
                        rules={buildRules(key, p, false)}
                        extra={p['x-ui']?.help}
                        valuePropName={p.type === 'boolean' ? 'checked' : 'value'}
                        {...secretMaskProps(key, p, maskSecrets)}
                      >
                        {renderControl(key, p)}
                      </Form.Item>
                    </Col>
                  ))}
                </Row>
              </>
            )}
          </Card>
        )
      })}
    </div>
  )
}

function buildRules(key: string, p: ParamProperty, isRequired: boolean) {
  const rules: Record<string, unknown>[] = []
  if (isRequired) {
    rules.push({
      required: true,
      message: `请填写 ${p.title ?? key}`,
      whitespace: p.type !== 'boolean' && p.type !== 'array',
    })
  }
  if (p.pattern) {
    rules.push({ pattern: new RegExp(p.pattern), message: '格式不符合要求' })
  }
  if (p.minLength !== undefined) {
    rules.push({ min: p.minLength, message: `长度不得少于 ${p.minLength}` })
  }
  if (p.maxLength !== undefined) {
    rules.push({ max: p.maxLength, message: `长度不得超过 ${p.maxLength}` })
  }
  if (p.type === 'integer' || p.type === 'number') {
    if (p.minimum !== undefined) rules.push({ type: 'number', min: p.minimum, message: `不得小于 ${p.minimum}` })
    if (p.maximum !== undefined) rules.push({ type: 'number', max: p.maximum, message: `不得大于 ${p.maximum}` })
  }
  return rules
}
