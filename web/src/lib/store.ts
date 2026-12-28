import { reactive } from 'vue'
import { get, setToken, type Row } from './api'
import { lang, useLang } from './i18n'

export interface Field {
  name: string; label: string; type: string; enum?: string; ref?: string; hint?: string; def?: any
  req?: boolean; list?: boolean; search?: boolean; ro?: boolean; fixed?: boolean; secret?: boolean; max?: number
}
export interface Entity { label: string; one: string; fields: Field[]; ops: string; base: boolean }
export interface Opt { value: string; label: string; color?: string }

export const S = reactive({
  pub: { title: 'SmartIoT', logo: '', copyright: '', demo: false, version: '' },
  me: null as Row | null,
  perms: new Set<string>(),
  entities: {} as Record<string, Entity>,
  enums: {} as Record<string, Opt[]>,
  dicts: {} as Record<string, Opt[]>,
  unread: 0,
  /** Without departments, forms do not ask for one. */
  depts: false,
  /** Set by a page to show the name of what it displays, e.g. a device. */
  title: '',
  dark: localStorage.getItem('dark') === '1',
  slim: localStorage.getItem('slim') === '1',
  /** Shown without menu and header, inside another page. */
  bare: false,
})

/** True when the user has one of the permissions, written as "a|b". */
export const can = (code: string) => !code || code.split('|').some((c) => S.perms.has(c))
export const ent = (n: string): Entity => S.entities[n] || { label: n, fields: [], ops: '', base: false }
export const opts = (n: string): Opt[] => S.enums[n] || []
export const label = (n: string, v: any): string => opts(n).find((o) => o.value === v)?.label ?? (v || '')

export async function loadPublic() {
  Object.assign(S.pub, await get('/public'))
  document.title = S.pub.title
}

export async function loadMe() {
  const me = await get('/me')
  S.perms = new Set(me.perms)
  if (me.lang && me.lang !== lang.value) await useLang(me.lang)
  document.title = me.title || S.pub.title
  await loadMeta()
  S.me = me
}

export async function loadMeta() {
  const [m, d] = await Promise.all([get('/meta'), get('/dicts')])
  S.entities = m.entities
  S.enums = m.enums
  S.depts = m.depts
  S.dicts = d
}


export function forget() {
  setToken('')
  S.me = null
  S.perms = new Set()
}

export function setDark(on: boolean) {
  S.dark = on
  localStorage.setItem('dark', on ? '1' : '0')
  document.documentElement.classList.toggle('dark', on)
}
setDark(S.dark)
