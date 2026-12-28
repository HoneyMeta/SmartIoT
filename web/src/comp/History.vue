<script setup lang="ts">
// Curves of one device. Properties with the same unit share a chart; different units get their own, never a second scale.
import { computed, ref, watch } from 'vue'
import { get } from '../lib/api'
import { num, time } from '../lib/fmt'
import { esc, tipRow } from '../lib/palette'
import { text, type Prop } from '../lib/tsl'
import { show } from '../lib/ui'
import Chart from './Chart.vue'

const p = defineProps<{ device: number; props: Prop[]; from: string; to: string; step?: string; height?: string; tick?: number }>()
interface Bucket { t: number; avg: number; min: number; max: number; last: number; count: number }
const data = ref<Record<string, Bucket[]>>({}), step = ref(0), loading = ref(false)
let n = 0

async function load() {
  if (!p.props.length) return void (data.value = {})
  const me = ++n
  loading.value = true
  try {
    const r = await get(`/device/${p.device}/history`, { ident: p.props.map((x) => x.id).join(','), from: p.from, to: p.to, step: p.step || 'auto' })
    if (me !== n) return
    data.value = r.series
    step.value = r.step
  } catch (e) {
    show(e)
  } finally {
    if (me === n) loading.value = false
  }
}
watch(() => [p.device, p.from, p.to, p.step, p.tick, p.props.map((x) => x.id).join()], load, { immediate: true })

const groups = computed(() => {
  const m = new Map<string, Prop[]>()
  for (const x of p.props) {
    const k = x.type === 'bool' ? 'bool:' + x.id : x.unit || x.id
    m.set(k, [...(m.get(k) || []), x])
  }
  // At most six curves in one picture.
  return [...m.values()].flatMap((l) => (l.length > 6 ? [l.slice(0, 6), l.slice(6)] : [l]))
})
const options = computed(() => (void data.value, groups.value).map((g) => (c: any, s: string[]) => { // reading data here makes new options when it arrives
  const bool = g[0].type === 'bool', one = g.length === 1, gap = Math.max(step.value * 1000 * 3, 60000)
  const points = (l: Bucket[], k: 'avg' | 'min' | 'max' | 'last') => {
    const o: any[] = []
    l.forEach((b, i) => {
      if (i && b.t - l[i - 1].t > gap * 4) o.push([b.t - 1, null]) // a real gap stays a gap
      o.push([b.t, b[k]])
    })
    return o
  }
  const lines = g.map((x, i) => ({ name: x.name, type: 'line', color: s[i], showSymbol: (data.value[x.id]?.length || 0) < 3, symbolSize: 8, lineStyle: { width: 2 }, step: bool ? 'end' : undefined, data: points(data.value[x.id] || [], bool ? 'last' : 'avg'), z: 3 }))
  const l = data.value[g[0].id] || []
  // One curve alone also shows how far the values spread inside each slice.
  const band = one && !bool && l.some((b) => b.max > b.min) ? [
    { type: 'line', stack: 'band', lineStyle: { opacity: 0 }, symbol: 'none', silent: true, data: points(l, 'min'), z: 1 },
    { type: 'line', stack: 'band', lineStyle: { opacity: 0 }, symbol: 'none', silent: true, areaStyle: { color: s[0], opacity: 0.16 }, data: l.map((b) => [b.t, b.max - b.min]), z: 1 }] : []
  return {
    legend: one ? undefined : { data: g.map((x) => x.name) },
    xAxis: { type: 'time', min: new Date(p.from), max: new Date(p.to), splitLine: { show: false } },
    yAxis: bool ? { type: 'value', min: 0, max: 1, interval: 1, axisLabel: { formatter: (v: number) => text(g[0], v === 1), color: c.dim } } : { type: 'value', scale: true, splitNumber: 4 },
    tooltip: {
      trigger: 'axis', axisPointer: { type: 'line', lineStyle: { color: c.faint } },
      formatter: (a: any[]) => {
        const at = a[0]?.axisValue
        const rows = g.map((x, i) => {
          const b = (data.value[x.id] || []).find((y) => y.t === a.find((q) => q.seriesName === x.name)?.data?.[0])
          if (!b) return ''
          return tipRow(s[i], bool ? text(x, b.last === 1) : `${num(b.avg, x.digits ?? 2)} ${x.unit || ''}`, x.name + (one && !bool && b.max > b.min ? ` ${num(b.min)} ~ ${num(b.max)}` : ''))
        }).join('')
        return `<div style="opacity:.7">${esc(time(at))}</div>${rows}`
      },
    },
    series: [...band, ...lines],
  }
}))
const empty = (g: Prop[]) => !loading.value && g.every((x) => !data.value[x.id]?.length)
</script>

<template>
  <div v-loading="loading && !Object.keys(data).length">
    <div v-for="(g, i) in groups" :key="g.map((x) => x.id).join()" class="one">
      <h4>{{ g.length === 1 ? g[0].name : $t('{0} 等 {1} 项', g[0].name, g.length) }}<small v-if="g[0].unit && g[0].type !== 'bool'">{{ g[0].unit }}</small></h4>
      <div v-if="empty(g)" class="empty small">{{ $t('这段时间没有数据') }}</div>
      <Chart v-else :option="options[i]" :height="g[0].type === 'bool' ? '110px' : height || '210px'" :group="'h' + device" />
    </div>
  </div>
</template>

<style scoped>
.one { padding: 6px 0 14px; }
.one + .one { border-top: 1px solid var(--line); padding-top: 14px; }
h4 { font-size: 13.5px; font-weight: 600; margin-bottom: 4px; }
small { margin-left: 8px; font-weight: 400; color: var(--dim); }
</style>
