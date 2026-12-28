// What the rule editors know: thing models by product or device, the kinds of nodes, and how conditions read in words.
import { reactive } from 'vue'
import { get, type Row } from './api'
import { cronText } from './fmt'
import { t } from './i18n'
import { label } from './store'
import { text, tslOf, type Prop, type TSL } from './tsl'

export interface Cond { type?: string; device?: number; prop?: string; op?: string; value?: any; value2?: any; state?: string; from?: string; to?: string; days?: number[]; expr?: string }
export interface Group { match?: string; items: Cond[] }
export interface GNode { id: string; type: string; name: string; data: Row; x: number; y: number }
export interface GEdge { from: string; to: string; port: string }

const none = tslOf(null)
const models = reactive<Record<string, { name: string; tsl: TSL; product: number }>>({}), asked = new Set<string>()
function ask(key: string, f: () => Promise<{ name: string; tsl: any; product: number }>) {
  if (asked.has(key)) return
  asked.add(key)
  f().then((x) => (models[key] = { ...x, tsl: tslOf(x.tsl) })).catch(() => asked.delete(key))
}
/** Thing model of a product. Empty until it has arrived; reading it again inside a template or computed is enough. */
export function productModel(id?: number): TSL {
  if (!id) return none
  ask('p' + id, async () => { const r = (await get('/e/product/' + id)).row; return { name: r.name, tsl: r.tsl, product: id } })
  return models['p' + id]?.tsl || none
}
export function deviceModel(id?: number): TSL {
  if (!id) return none
  ask('d' + id, async () => { const r = await get('/device/' + id); return { name: r.device.name, tsl: r.product.tsl, product: r.product.id } })
  return models['d' + id]?.tsl || none
}
export const deviceName = (id?: number) => { if (!id) return ''; deviceModel(id); return models['d' + id]?.name || '#' + id }
/** Model of the chosen device, or of the product that starts the rule. */
export const modelOf = (device: number | undefined, product: number | undefined, first?: number) => (device ? deviceModel(device) : product ? productModel(product) : deviceModel(first))

export const opNames: Record<string, string> = { '>': '大于', '>=': '大于等于', '<': '小于', '<=': '小于等于', '==': '等于', '!=': '不等于', between: '在范围内', outside: '超出范围', contains: '包含', in: '是其中之一', changed: '有变化' }
const signs: Record<string, string> = { '>': '>', '>=': '≥', '<': '<', '<=': '≤', '==': '=', '!=': '≠' }
export function opsFor(p?: Prop): string[] {
  if (!p) return Object.keys(opNames)
  if (p.type === 'bool') return ['==', 'changed']
  if (p.type === 'enum') return ['==', '!=', 'in', 'changed']
  if (p.type === 'int' || p.type === 'float' || p.type === 'time') return ['>', '>=', '<', '<=', '==', '!=', 'between', 'outside', 'changed']
  return ['==', '!=', 'contains', 'in', 'changed']
}
export const weekdays = ['一', '二', '三', '四', '五', '六', '日']

export function condText(c: Cond, m: TSL): string {
  const who = c.device ? deviceName(c.device) + ' ' : ''
  switch (c.type || 'prop') {
    case 'state': return who + (c.state === 'offline' ? t('离线') : t('在线'))
    case 'time': return `${c.from || '00:00'}–${c.to || '24:00'}` + (c.days?.length && c.days.length < 7 ? ' ' + t('周') + c.days.map((d) => t(weekdays[d - 1])).join('、') : '')
    case 'expr': return c.expr || ''
  }
  const p = (c.device ? deviceModel(c.device) : m).properties.find((x) => x.id === c.prop), v = (x: any) => (p && x !== undefined ? text(p, x) : String(x ?? ''))
  const n = who + (p?.name || c.prop || '?')
  if (c.op === 'changed') return n + ' ' + t('有变化')
  if (c.op === 'between' || c.op === 'outside') return `${n} ${t(opNames[c.op])} ${v(c.value)}–${v(c.value2)}${p?.unit || ''}`
  if (c.op === 'contains' || c.op === 'in') return `${n} ${t(opNames[c.op])} ${Array.isArray(c.value) ? c.value.map(v).join('、') : v(c.value)}`
  return `${n} ${signs[c.op || ''] || '?'} ${v(c.value)}${p?.unit && p.type !== 'enum' ? ' ' + p.unit : ''}`
}
export const groupText = (g: Group | null | undefined, m: TSL) => (g?.items || []).map((c) => condText(c, m)).join(g?.match === 'any' ? ` ${t('或')} ` : ` ${t('且')} `)

export interface Kind { type: string; name: string; group: string; hint: string; form?: boolean; blank: () => Row }
export const kinds: Kind[] = [
  { type: 'trigger.device', name: '设备触发', group: 'trigger', hint: '设备上报、上线、离线或发生事件时开始', blank: () => ({ type: 'device', on: 'props', product: 0, devices: [], conds: { match: 'all', items: [] } }) },
  { type: 'trigger.timer', name: '定时触发', group: 'trigger', hint: '到了时间就开始', blank: () => ({ type: 'timer', cron: '0 8 * * *' }) },
  { type: 'trigger.alert', name: '告警触发', group: 'trigger', hint: '发生告警或告警恢复时开始', blank: () => ({ type: 'alert', when: 'raise', rules: [], levels: [] }) },
  { type: 'trigger.manual', name: '手动执行', group: 'trigger', hint: '由人点一下', blank: () => ({ type: 'manual' }) },
  { type: 'cond', name: '条件判断', group: 'logic', hint: '满足走“是”，不满足走“否”', blank: () => ({ match: 'all', items: [{ type: 'prop', op: '>' }] }) },
  { type: 'switch', name: '多路分支', group: 'logic', hint: '按一个值走不同的路', blank: () => ({ value: '', cases: [{ op: '==', value: '', port: '1' }] }) },
  { type: 'delay', name: '延时', group: 'logic', hint: '等一会儿再往下', form: true, blank: () => ({ seconds: 5 }) },
  { type: 'throttle', name: '限制频率', group: 'logic', hint: '一段时间内只放行一次', blank: () => ({ seconds: 300, per: 'device' }) },
  { type: 'count', name: '累计次数', group: 'logic', hint: '一段时间内达到次数才放行', blank: () => ({ times: 3, seconds: 600, per: 'device' }) },
  { type: 'read', name: '读设备数据', group: 'data', hint: '取另一台设备现在的值', blank: () => ({ device: 0, props: {} }) },
  { type: 'stat', name: '统计历史', group: 'data', hint: '算一段时间的平均、最大、累计', blank: () => ({ device: 0, prop: '', fn: 'avg', seconds: 3600, as: '' }) },
  { type: 'set', name: '设变量', group: 'data', hint: '算一个值，留给后面用', blank: () => ({ vars: {} }) },
  { type: 'script', name: '脚本', group: 'data', hint: '用 JavaScript 处理消息', blank: () => ({ code: 'function transform(msg) {\n  // msg.props、msg.device、msg.vars\n  return msg;\n}\n' }) },
  { type: 'device', name: '控制设备', group: 'action', hint: '设置属性或调用功能', form: true, blank: () => ({ device: 0, kind: 'property', ident: '', params: {} }) },
  { type: 'notify', name: '发通知', group: 'action', hint: '邮件、群消息、站内消息等', form: true, blank: () => ({ templates: [], users: [], title: '', content: '' }) },
  { type: 'alert', name: '产生告警', group: 'action', hint: '记一条告警', form: true, blank: () => ({ device: 0, name: '', level: 'warn', detail: '' }) },
  { type: 'http', name: '调用接口', group: 'action', hint: '请求别的系统', form: true, blank: () => ({ method: 'POST', url: '', headers: {}, body: '' }) },
  { type: 'mqtt', name: '发 MQTT 消息', group: 'action', hint: '发到平台自己的 MQTT 服务', form: true, blank: () => ({ topic: '', body: '' }) },
  { type: 'scene', name: '执行场景', group: 'action', hint: '运行另一个场景', form: true, blank: () => ({ scene: 0 }) },
  { type: 'log', name: '写日志', group: 'action', hint: '记在运行记录里，调试用', form: true, blank: () => ({ text: '' }) },
]
export const kindOf = (type: string) => kinds.find((k) => k.type === type)
export const groups: Record<string, { name: string; color: string }> = { trigger: { name: '开始', color: 'var(--honey)' }, logic: { name: '判断', color: '#6f56c0' }, data: { name: '数据', color: '#2f7fb5' }, action: { name: '动作', color: '#1b9a5e' } }

/** Exits of a node: [name, words]. */
export function ports(n: GNode): [string, string][] {
  if (n.type === 'cond') return [['yes', t('是')], ['no', t('否')]]
  if (n.type === 'switch') return [...((n.data.cases || []) as Row[]).filter((c) => c.port).map((c) => [c.port, c.port] as [string, string]), ['else', t('其他')]]
  if (n.type.startsWith('trigger.') || ['delay', 'throttle', 'count', 'set', 'log', 'read'].includes(n.type)) return [['', '']]
  if (n.type === 'script') return [['', ''], ['fail', t('失败')]]
  return [['', t('成功')], ['fail', t('失败')]]
}

export const statNames: Record<string, string> = { avg: '平均值', min: '最小值', max: '最大值', sum: '合计', diff: '末值减初值（用量）', count: '上报次数', first: '最早的值', last: '最新的值' }
const secs = (s: number) => (s % 3600 === 0 && s ? s / 3600 + ' ' + t('小时') : s % 60 === 0 && s ? s / 60 + ' ' + t('分') : s + ' ' + t('秒'))
/** One line that says what a node does. */
export function brief(type: string, d: Row, product = 0): string {
  const who = () => (d.device ? deviceName(d.device) : t('触发设备'))
  switch (type) {
    case 'trigger.device': {
      const m = modelOf(0, d.product, d.devices?.[0])
      return ({ props: groupText(d.conds, m) || t('每次上报'), event: m.events.find((e) => e.id === d.event)?.name || d.event || t('事件'), online: t('上线'), offline: t('离线'), any: t('任何消息') } as Row)[d.on] || ''
    }
    case 'trigger.timer': return cronText(d.cron)
    case 'trigger.alert': return ({ raise: t('告警发生时'), recover: t('告警恢复时'), both: t('发生和恢复时') } as Row)[d.when || 'raise']
    case 'cond': return groupText(d as Group, productModel(product))
    case 'switch': return String(d.value ?? '')
    case 'delay': return secs(d.seconds || 0)
    case 'throttle': return t('{0} 内一次', secs(d.seconds || 0))
    case 'count': return t('{0} 内 {1} 次', secs(d.seconds || 0), d.times)
    case 'read': return who() + ' ' + Object.keys(d.props || {}).join('、')
    case 'stat': { const m = d.device ? deviceModel(d.device) : productModel(product); return `${who()} ${m.properties.find((x) => x.id === d.prop)?.name || d.prop} ${secs(d.seconds || 0)} ${t(statNames[d.fn] || d.fn)}` }
    case 'set': return Object.entries(d.vars || {}).map(([k, v]) => `${k} = ${v}`).join('，')
    case 'script': return 'JavaScript'
    case 'device': {
      const m = d.device ? deviceModel(d.device) : productModel(product)
      return who() + ' ' + (d.kind === 'service' ? m.services.find((s) => s.id === d.ident)?.name || d.ident : Object.entries(d.params || {}).map(([k, v]) => { const p = m.properties.find((x) => x.id === k); return `${p?.name || k} = ${p ? text(p, v) : v}` }).join('，'))
    }
    case 'notify': return d.title || d.content || t('{0} 种方式', d.templates?.length || 0)
    case 'alert': return `${label('alert_level', d.level)} ${d.name}`
    case 'http': return `${d.method} ${d.url}`
    case 'mqtt': return d.topic
    case 'log': return d.text
  }
  return ''
}

/** The graph a form stands for, laid out from left to right. */
export function toGraph(s: Row): { nodes: GNode[]; edges: GEdge[] } {
  const nodes: GNode[] = [], edges: GEdge[] = []
  let last: string[] = [], port = '', x = 60
  ;(s.triggers || []).forEach((d: Row, i: number) => { nodes.push({ id: 't' + (i + 1), type: 'trigger.' + d.type, name: '', data: d, x, y: 80 + i * 110 }); last.push('t' + (i + 1)) })
  const mid = 80 + Math.max(0, last.length - 1) * 55
  const add = (id: string, type: string, data: Row) => { x += 270; nodes.push({ id, type, name: '', data, x, y: mid }); last.forEach((l) => edges.push({ from: l, to: id, port })); last = [id]; port = '' }
  if (s.conds?.items?.length) { add('c', 'cond', s.conds); port = 'yes' }
  for (const [i, a] of (s.actions || []).entries()) { const { type, ...d } = a; add('a' + (i + 1), type, d) }
  return { nodes, edges }
}
