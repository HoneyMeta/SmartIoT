// One WebSocket per page. Components ask for devices and kinds; the connection carries the sum of what they want.
import { onScopeDispose, ref, watch, type Ref } from 'vue'
import { getToken } from './api'
import { lang } from './i18n'

export interface Push { kind: string; device?: number; data: any; at: number }
interface Sub { devices: number[]; kinds: string[]; on: (m: Push) => void; back?: () => void }

const subs = new Set<Sub>()
let ws: WebSocket | null = null
let wait = 1000, timer = 0, lost = false
export const linked = ref(false)

function want() {
  if (ws?.readyState !== WebSocket.OPEN) return
  const d = new Set<number>(), k = new Set<string>()
  for (const s of subs) {
    s.devices.forEach((x) => d.add(x))
    s.kinds.forEach((x) => k.add(x))
  }
  ws.send(JSON.stringify({ devices: [...d], kinds: [...k] }))
}

function open() {
  clearTimeout(timer)
  if (ws || !subs.size || !getToken()) return
  const w = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws?lang=${lang.value}&token=${encodeURIComponent(getToken())}`)
  ws = w
  w.onopen = () => {
    wait = 1000
    linked.value = true
    want()
    if (lost) subs.forEach((s) => s.back?.()) // messages were missed meanwhile
    lost = false
  }
  w.onmessage = (e) => {
    const m: Push = JSON.parse(e.data)
    for (const s of subs) if (s.kinds.includes(m.kind) || (m.device && s.devices.includes(m.device))) s.on(m)
  }
  w.onclose = () => {
    if (ws !== w) return
    ws = null
    linked.value = false
    lost = true
    if (subs.size && getToken()) timer = window.setTimeout(open, wait)
    wait = Math.min(wait * 1.7, 30000)
  }
}

let soon = 0
function changed() {
  clearTimeout(soon)
  soon = window.setTimeout(() => {
    open()
    want()
    if (!subs.size) hangUp()
  }, 50)
}

export function hangUp() {
  const w = ws
  ws = null
  linked.value = false
  lost = false
  w?.close()
}

/** Receives live data while the component exists. back() runs after a lost connection is restored: reload the state there. */
export function live(o: { devices?: Ref<number[]>; kinds?: string[]; on: (m: Push) => void; back?: () => void }) {
  const s: Sub = { devices: o.devices?.value ?? [], kinds: o.kinds ?? [], on: o.on, back: o.back }
  subs.add(s)
  changed()
  if (o.devices) {
    watch(o.devices, (d) => {
      s.devices = d
      changed()
    }, { deep: true })
  }
  onScopeDispose(() => {
    subs.delete(s)
    changed()
  })
}
