<script setup lang="ts">
// The canvas of a scene: nodes are dragged, exits are pulled to the next node. Wheel moves, Ctrl+wheel zooms.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import type { Row } from '../lib/api'
import { brief, groups, kindOf, ports, type GEdge, type GNode } from '../lib/rules'
import { t } from '../lib/i18n'

const p = defineProps<{ readonly?: boolean; steps?: Row[]; product?: number }>()
const g = defineModel<{ nodes: GNode[]; edges: GEdge[] }>({ required: true })
const picked = defineModel<string>('picked', { default: '' })
const W = 208, H = 62
const box = ref<HTMLElement>(), view = ref({ x: 0, y: 0, k: 1 }), edge = ref(-1), pull = ref<{ from: string; port: string; x: number; y: number } | null>(null), over = ref('')
const by = computed(() => new Map(g.value.nodes.map((n) => [n.id, n])))
const high = (n: GNode) => Math.max(H, 22 + ports(n).length * 22)
const out = (n: GNode, port: string) => { const l = ports(n), i = Math.max(0, l.findIndex((x) => x[0] === port)); return { x: n.x + W, y: n.y + (l.length < 2 ? high(n) / 2 : (high(n) * (i + 0.5)) / l.length) } }
const curve = (a: { x: number; y: number }, b: { x: number; y: number }) => { const d = Math.max(40, Math.abs(b.x - a.x) / 2); return `M${a.x},${a.y} C${a.x + d},${a.y} ${b.x - d},${b.y} ${b.x},${b.y}` }
const lines = computed(() => g.value.edges.map((e) => { const a = by.value.get(e.from), b = by.value.get(e.to); return a && b ? curve(out(a, e.port === '*' ? '' : e.port), { x: b.x, y: b.y + high(b) / 2 }) : '' }))
const at = (e: MouseEvent) => { const r = box.value!.getBoundingClientRect(); return { x: (e.clientX - r.left - view.value.x) / view.value.k, y: (e.clientY - r.top - view.value.y) / view.value.k } }

function drag(e: PointerEvent, move: (dx: number, dy: number, e: PointerEvent) => void, end?: (e: PointerEvent) => void) {
  const x = e.clientX, y = e.clientY
  const mv = (m: PointerEvent) => move(m.clientX - x, m.clientY - y, m)
  const up = (m: PointerEvent) => { removeEventListener('pointermove', mv); removeEventListener('pointerup', up); end?.(m) }
  addEventListener('pointermove', mv)
  addEventListener('pointerup', up)
}
function pan(e: PointerEvent) {
  if (e.button > 1) return
  picked.value = ''
  edge.value = -1
  box.value?.focus()
  const s = { ...view.value }
  drag(e, (dx, dy) => (view.value = { ...s, x: s.x + dx, y: s.y + dy }))
}
function hold(e: PointerEvent, n: GNode) {
  picked.value = n.id
  edge.value = -1
  box.value?.focus()
  const x = n.x, y = n.y
  drag(e, (dx, dy) => { if (p.readonly) return; n.x = Math.round((x + dx / view.value.k) / 10) * 10; n.y = Math.round((y + dy / view.value.k) / 10) * 10 }, () => show(n))
}
function draw(e: PointerEvent, n: GNode, port: string) {
  if (p.readonly) return
  pull.value = { from: n.id, port, ...at(e) }
  drag(e, (_x, _y, m) => { pull.value = { from: n.id, port, ...at(m) }; over.value = hit(at(m)) }, (m) => {
    const to = hit(at(m))
    pull.value = null
    over.value = ''
    if (!to || to === n.id || by.value.get(to)!.type.startsWith('trigger.')) return
    if (!g.value.edges.some((x) => x.from === n.id && x.to === to && x.port === port)) g.value.edges.push({ from: n.id, to, port })
  })
}
const hit = (q: { x: number; y: number }) => g.value.nodes.find((n) => q.x > n.x - 14 && q.x < n.x + W && q.y > n.y - 6 && q.y < n.y + high(n) + 6)?.id || ''
function wheel(e: WheelEvent) {
  const v = view.value
  if (!e.ctrlKey) return void (view.value = { ...v, x: v.x - e.deltaX, y: v.y - e.deltaY })
  zoom(e.deltaY < 0 ? 1.12 : 1 / 1.12, e.clientX - box.value!.getBoundingClientRect().left, e.clientY - box.value!.getBoundingClientRect().top)
}
function zoom(f: number, x = box.value!.clientWidth / 2, y = box.value!.clientHeight / 2) {
  const v = view.value, k = Math.min(2, Math.max(0.3, v.k * f))
  view.value = { k, x: x - ((x - v.x) * k) / v.k, y: y - ((y - v.y) * k) / v.k }
}
function fit() {
  const l = g.value.nodes, b = box.value!
  if (!l.length || !b) return
  const x0 = Math.min(...l.map((n) => n.x)), y0 = Math.min(...l.map((n) => n.y)), x1 = Math.max(...l.map((n) => n.x + W)), y1 = Math.max(...l.map((n) => n.y + high(n)))
  const k = Math.min(1, (b.clientWidth - 60) / (x1 - x0), (b.clientHeight - 60) / (y1 - y0))
  view.value = { k, x: (b.clientWidth - (x1 - x0) * k) / 2 - x0 * k, y: (b.clientHeight - (y1 - y0) * k) / 2 - y0 * k }
}
/** Puts every node one column behind the last one that leads to it. */
function tidy() {
  const col = new Map<string, number>(), next = (id: string, c: number, seen: string[]) => {
    if (seen.includes(id) || (col.get(id) ?? -1) >= c) return
    col.set(id, c)
    g.value.edges.filter((e) => e.from === id).forEach((e) => next(e.to, c + 1, [...seen, id]))
  }
  g.value.nodes.filter((n) => !g.value.edges.some((e) => e.to === n.id)).forEach((n) => next(n.id, 0, []))
  const rows: Record<number, number> = {}
  for (const n of [...g.value.nodes].sort((a, b) => a.y - b.y)) { const c = col.get(n.id) ?? 0; n.x = 60 + c * 280; n.y = 60 + (rows[c] || 0); rows[c] = (rows[c] || 0) + high(n) + 40 }
  setTimeout(fit)
}
function drop(id: string) {
  g.value.nodes = g.value.nodes.filter((n) => n.id !== id)
  g.value.edges = g.value.edges.filter((e) => e.from !== id && e.to !== id)
  picked.value = ''
}
function key(e: KeyboardEvent) {
  if (p.readonly || !['Delete', 'Backspace'].includes(e.key) || e.target !== box.value) return
  e.preventDefault()
  if (edge.value >= 0) { g.value.edges.splice(edge.value, 1); edge.value = -1 } else if (picked.value) drop(picked.value)
}
function add(type: string, q?: { x: number; y: number }) {
  const k = kindOf(type)!
  let i = 1
  while (by.value.has('n' + i)) i++
  const last = by.value.get(picked.value), c = q || (last ? { x: last.x + 280, y: last.y } : { x: (box.value!.clientWidth / 2 - view.value.x) / view.value.k - W / 2, y: (box.value!.clientHeight / 2 - view.value.y) / view.value.k - H / 2 })
  while (g.value.nodes.some((n) => Math.abs(n.x - c.x) < 40 && Math.abs(n.y - c.y) < 40)) c.y += 90
  const { ...data } = k.blank()
  g.value.nodes.push({ id: 'n' + i, type, name: '', data, x: Math.round(c.x / 10) * 10, y: Math.round(c.y / 10) * 10 })
  // A click on the palette goes on from the node that is selected.
  if (last && !q && !type.startsWith('trigger.')) { const f = ports(last).find(([x]) => !g.value.edges.some((e) => e.from === last.id && e.port === x)); if (f) g.value.edges.push({ from: last.id, to: 'n' + i, port: f[0] }) }
  picked.value = 'n' + i
  show(g.value.nodes.at(-1)!)
}
/** Moves the picture just enough for a node to be seen. The side panel may open at the same moment and take room, hence the wait. */
function show(n: GNode) {
  setTimeout(() => {
    const b = box.value
    if (!b) return
    const v = view.value, x = v.x + n.x * v.k, y = v.y + n.y * v.k, w = W * v.k, h = high(n) * v.k
    const dx = x + w > b.clientWidth - 30 ? b.clientWidth - 30 - x - w : x < 30 ? 30 - x : 0, dy = y + h > b.clientHeight - 60 ? b.clientHeight - 60 - y - h : y < 20 ? 20 - y : 0
    if (dx || dy) view.value = { ...v, x: v.x + dx, y: v.y + dy }
  }, 60)
}
const dropped = (e: DragEvent) => { const type = e.dataTransfer?.getData('node'); if (type) { const q = at(e); add(type, { x: q.x - W / 2, y: q.y - H / 2 }) } }
const ran = computed(() => new Map((p.steps || []).map((s, i) => [s.node, { ...s, no: i + 1 }] as [string, Row])))
onMounted(() => { setTimeout(fit); box.value?.addEventListener('wheel', stop, { passive: false }) })
const stop = (e: Event) => e.preventDefault()
onBeforeUnmount(() => box.value?.removeEventListener('wheel', stop))
defineExpose({ add, fit, tidy, drop })
</script>

<template>
  <div ref="box" class="flow" tabindex="0" :style="{ '--gx': view.x + 'px', '--gy': view.y + 'px', '--gs': 20 * view.k + 'px' }" @pointerdown.self="pan" @wheel="wheel" @keydown="key" @dragover.prevent @drop.prevent="dropped">
    <div class="world" :style="{ transform: `translate(${view.x}px,${view.y}px) scale(${view.k})` }">
      <svg><defs><marker id="tip" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="8" markerHeight="8" orient="auto"><path d="M0,0 L8,4 L0,8 z" /></marker></defs>
        <g v-for="(d, i) in lines" :key="i" :class="{ on: edge === i }" @pointerdown.stop="((edge = i), (picked = ''), box!.focus())"><path :d="d" class="hit" /><path :d="d" class="line" marker-end="url(#tip)" /></g>
        <path v-if="pull" class="line new" :d="curve(out(by.get(pull.from)!, pull.port), pull)" /></svg>
      <div v-for="n in g.nodes" :key="n.id" class="node" :class="{ on: picked === n.id, over: over === n.id, bad: ran.get(n.id)?.err, ran: ran.has(n.id) }" :style="{ left: n.x + 'px', top: n.y + 'px', width: W + 'px', height: high(n) + 'px', '--c': groups[kindOf(n.type)?.group || 'action'].color }" @pointerdown.stop="hold($event, n)">
        <b class="cut">{{ n.name || $t(kindOf(n.type)?.name || n.type) }}</b><small class="cut" :title="brief(n.type, n.data, product)">{{ brief(n.type, n.data, product) || $t(kindOf(n.type)?.hint || '') }}</small>
        <u v-if="!n.type.startsWith('trigger.')" class="in" /><i v-for="([k, l], i) in ports(n)" :key="k" :style="{ top: (high(n) * (i + 0.5)) / ports(n).length + 'px' }" :class="{ no: k === 'fail' || k === 'no' }" @pointerdown.stop="draw($event, n, k)"><em v-if="l && ports(n).length > 1">{{ l }}</em></i>
        <span v-if="ran.has(n.id)" class="no">{{ ran.get(n.id)!.no }}</span></div>
    </div>
    <div class="zoom"><button @click="zoom(1.2)">+</button><button @click="zoom(1 / 1.2)">−</button><button @click="fit">{{ $t('适应') }}</button><button v-if="!readonly" @click="tidy">{{ $t('整理') }}</button></div>
    <p v-if="!g.nodes.length" class="none">{{ t('从左边拖一个“开始”节点到这里') }}</p>
  </div>
</template>

<style scoped>
.flow { position: relative; overflow: hidden; height: 100%; outline: none; touch-action: none; background: radial-gradient(circle, var(--line) 1.1px, transparent 1.3px) var(--gx) var(--gy) / var(--gs) var(--gs), var(--panel-2); }
.world { position: absolute; inset: 0; transform-origin: 0 0; pointer-events: none; } svg { position: absolute; overflow: visible; width: 1px; height: 1px; } svg g, .node { pointer-events: auto; }
.line { fill: none; stroke: var(--off); stroke-width: 1.8; } #tip path { fill: var(--off); } .hit { fill: none; stroke: transparent; stroke-width: 14; cursor: pointer; } g:hover .line { stroke: var(--el-color-primary); } g.on .line { stroke: var(--honey); stroke-width: 3; } .new { stroke: var(--honey); stroke-dasharray: 5 4; }
.node { position: absolute; background: var(--panel); border: 1px solid var(--line); border-left: 4px solid var(--c); border-radius: 8px; padding: 0 30px 0 12px; display: flex; flex-direction: column; justify-content: center; cursor: grab; user-select: none; box-shadow: 0 1px 3px rgb(16 33 43 / 8%); }
.node b { font-size: 13.5px; font-weight: 600; } .node small { color: var(--dim); font-size: 12px; } .node.on { box-shadow: 0 0 0 2px var(--honey); } .node.over { box-shadow: 0 0 0 2px var(--el-color-primary); } .node.ran { border-color: var(--on); } .node.bad { border-color: var(--bad); }
.node i, .node u { position: absolute; width: 11px; height: 11px; border-radius: 50%; background: var(--panel); border: 2px solid var(--off); } .node u { left: -8px; top: 50%; margin-top: -6px; pointer-events: none; } .node i { right: -7px; margin-top: -6px; cursor: crosshair; } .node i::after { content: ''; position: absolute; inset: -9px; } .node i:hover { border-color: var(--honey); background: var(--honey); } .node i.no { border-color: var(--bad); }
em { position: absolute; right: 14px; top: -5px; font: 11px/1.4 var(--el-font-family); color: var(--dim); white-space: nowrap; max-width: 60px; overflow: hidden; } span.no { position: absolute; left: -11px; top: -9px; width: 18px; height: 18px; border-radius: 50%; background: var(--on); color: #fff; font: 600 11px/18px var(--num); text-align: center; } .bad span.no { background: var(--bad); }
.zoom { position: absolute; right: 12px; bottom: 12px; display: flex; background: var(--panel); border: 1px solid var(--line); border-radius: 7px; overflow: hidden; } .zoom button { border: 0; background: none; color: var(--text); padding: 5px 11px; cursor: pointer; font: inherit; font-size: 13px; } .zoom button + button { border-left: 1px solid var(--line); } .zoom button:hover { background: var(--panel-2); } .none { position: absolute; inset: 0; display: grid; place-items: center; color: var(--dim); pointer-events: none; }
</style>
