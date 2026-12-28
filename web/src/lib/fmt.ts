import { t } from './i18n'

const p2 = (n: number) => String(n).padStart(2, '0')
type T = string | number | Date | null | undefined

export function time(v: T, sec = true): string {
  if (!v) return ''
  const d = new Date(v)
  if (isNaN(+d) || d.getFullYear() < 1971) return ''
  return `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())} ${p2(d.getHours())}:${p2(d.getMinutes())}` + (sec ? ':' + p2(d.getSeconds()) : '')
}
export const day = (v: T) => time(v, false).slice(0, 10)
export const clock = (v: T) => time(v).slice(11)

export function ago(v: T): string {
  if (!v) return ''
  const s = (Date.now() - +new Date(v)) / 1000
  if (s < 60) return t('刚刚')
  if (s < 3600) return t('{0} 分钟前', Math.floor(s / 60))
  if (s < 86400) return t('{0} 小时前', Math.floor(s / 3600))
  if (s < 86400 * 30) return t('{0} 天前', Math.floor(s / 86400))
  return day(v)
}

export function size(n?: number | null): string {
  if (n === undefined || n === null) return ''
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  while (n >= 1024 && i < 4) { n /= 1024; i++ }
  return (i ? n.toFixed(n < 10 ? 2 : 1) : n) + ' ' + u[i]
}

export function dur(s?: number | null): string {
  if (!s) return '0 ' + t('秒')
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60), x = Math.round(s % 60)
  const a = [d && d + ' ' + t('天'), h && h + ' ' + t('小时'), m && m + ' ' + t('分'), !d && x && x + ' ' + t('秒')].filter(Boolean)
  return a.slice(0, 2).join(' ') || '0 ' + t('秒')
}

export const num = (n: any, digits = 2): string =>
  typeof n === 'number' ? (Number.isInteger(n) ? n.toLocaleString('en-US') : String(+n.toFixed(digits))) : n === undefined || n === null ? '–' : String(n)

export const pretty = (v: any): string => (typeof v === 'string' ? v : JSON.stringify(v, null, 2))

/** Hours, minutes and seconds of a moment. */
export const hms = (v: T) => time(v).slice(11)
/** For file names: 20261223-143005 */
export const stamp = (v: T = Date.now()) => time(v).replace(/[-:]/g, '').replace(' ', '-')

/** A schedule of five fields in words; one that is out of the ordinary stays as it is. */
export function cronText(s?: string) {
  const a = (s || '').trim().split(/\s+/), [mi, h, d, mo, w] = a, n = (x: string) => /^\d+$/.test(x)
  if (a.length !== 5 || mo !== '*') return s || ''
  if (/^\*\/\d+$/.test(mi) && h === '*' && d === '*' && w === '*') return t('每 {0} 分钟', mi.slice(2))
  if (!n(mi)) return s!
  if (h === '*' && d === '*' && w === '*') return t('每小时第 {0} 分', mi)
  if (!n(h)) return s!
  const at = h.padStart(2, '0') + ':' + mi.padStart(2, '0'), days = ['日', '一', '二', '三', '四', '五', '六', '日']
  if (d === '*' && w === '*') return t('每天 {0}', at)
  if (w === '*' && n(d)) return t('每月 {0} 日 {1}', d, at)
  if (d !== '*') return s!
  if (w === '1-5') return t('工作日 {0}', at)
  if (/^\d(,\d)*$/.test(w)) return t('每周') + w.split(',').map((x) => t(days[+x])).join('、') + ' ' + at
  return s!
}
