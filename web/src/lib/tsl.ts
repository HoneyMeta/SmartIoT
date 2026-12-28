import { lang, t } from './i18n'
import { modelNames } from './modelNames'
import { time } from './fmt'

export interface Prop {
  id: string; name: string; nameEn?: string; type: 'int' | 'float' | 'bool' | 'enum' | 'text' | 'object' | 'array' | 'time'
  unit?: string; min?: number; max?: number; step?: number; digits?: number; enum?: Record<string, string>; trueName?: string; falseName?: string; maxLen?: number
  fields?: Prop[]; item?: Prop; write?: boolean; history?: boolean; chart?: boolean; monitor?: boolean; formula?: string; icon?: string; desc?: string; optional?: boolean; sort?: number
}
export interface Service { id: string; name: string; nameEn?: string; input?: Prop[]; output?: Prop[]; async?: boolean; danger?: boolean; desc?: string }
export interface Event { id: string; name: string; nameEn?: string; level: string; output?: Prop[]; desc?: string }
export interface TSL { properties: Prop[]; services: Service[]; events: Event[] }

export const propTypes: Record<string, string> = { int: '整数', float: '小数', bool: '开关', enum: '枚举', text: '文本', time: '时间', object: '结构体', array: '数组' }

export const rawTSL = (x: any): TSL => ({ properties: x?.properties || [], services: x?.services || [], events: x?.events || [] })
export const tslOf = (x: any): TSL => modelNames(rawTSL(x), lang.value === 'en-US')
export const numeric = (p?: Prop) => p?.type === 'int' || p?.type === 'float'
/** Properties whose history can be drawn as a curve. */
export const drawable = (p: Prop) => p.history !== false && (numeric(p) || p.type === 'bool')

/** The value the way people read it, without the unit. */
export function text(p: Prop | undefined, v: any): string {
  if (v === undefined || v === null || v === '') return '–'
  switch (p?.type) {
    case 'bool': return v === true || v === 1 || v === 'true' ? p.trueName || t('开') : p.falseName || t('关')
    case 'enum': return p.enum?.[String(v)] ?? String(v)
    case 'time': return time(v) || String(v)
    case 'int': case 'float': return typeof v === 'number' ? (p.digits !== undefined ? v.toFixed(p.digits) : String(+v.toFixed(4))) : String(v)
    case 'object': return (p.fields || []).map((f) => `${f.name} ${withUnit(f, v[f.id])}`).join('，') || JSON.stringify(v)
    case 'array': return Array.isArray(v) ? v.map((x) => text(p.item, x)).join('、') : String(v)
  }
  return typeof v === 'object' ? JSON.stringify(v) : String(v)
}
export const withUnit = (p: Prop | undefined, v: any) => text(p, v) + (p?.unit && v !== undefined && v !== null ? ' ' + p.unit : '')

export function blank(p: Prop): any {
  switch (p.type) {
    case 'int': case 'float': return p.min !== undefined && p.min > 0 ? p.min : 0
    case 'bool': return false
    case 'enum': return Object.keys(p.enum || {})[0] ?? ''
    case 'object': return Object.fromEntries((p.fields || []).map((f) => [f.id, blank(f)]))
    case 'array': return []
    case 'time': return Date.now()
  }
  return ''
}
