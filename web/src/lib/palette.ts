// Colours of charts. The order is fixed and was checked for colour-blind readers, light on white and dark on #11212a.
import { S } from './store'

const light = ['#0f7aa0', '#c27c06', '#6f56c0', '#7d8a12', '#3a7be0', '#c4497a'], dark = ['#2f9cc0', '#cf8f1f', '#9579dd', '#94a028', '#5a92ee', '#d3658d']
export const series = () => (S.dark ? dark : light)
const css = (n: string) => getComputedStyle(document.documentElement).getPropertyValue(n).trim()
export const ink = () => ({ text: css('--text'), dim: css('--dim'), faint: css('--faint'), line: css('--line'), panel: css('--panel'), on: css('--on'), off: css('--off'), never: css('--never'), warn: css('--warn'), bad: css('--bad'), info: css('--info'), hot: css('--hot') })

export const esc = (s: unknown) => String(s ?? '').replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
/** One line of a tooltip: the value first, then what it is. */
export const tipRow = (color: string, value: string, name: string) =>
  `<div style="display:flex;align-items:center;gap:8px;line-height:1.7"><i style="width:12px;height:3px;border-radius:2px;background:${color}"></i><b>${esc(value)}</b><span style="opacity:.7">${esc(name)}</span></div>`
