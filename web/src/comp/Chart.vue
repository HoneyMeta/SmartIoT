<script setup lang="ts">
import { BarChart, GaugeChart, LineChart, PieChart } from 'echarts/charts'
import { DataZoomComponent, GridComponent, LegendComponent, MarkLineComponent, TooltipComponent } from 'echarts/components'
import * as echarts from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ink, series } from '../lib/palette'
import { S } from '../lib/store'

echarts.use([BarChart, GaugeChart, LineChart, PieChart, DataZoomComponent, GridComponent, LegendComponent, MarkLineComponent, TooltipComponent, CanvasRenderer])

const p = withDefaults(defineProps<{ option: (c: ReturnType<typeof ink>, s: string[]) => any; height?: string; group?: string; /** Colours of a drawing instead of those of the page. */ look?: { ink: ReturnType<typeof ink>; series: string[] } }>(), { height: '240px' })
const emit = defineEmits<{ pick: [e: any] }>()
const el = ref<HTMLElement>()
let chart: echarts.ECharts | undefined, ro: ResizeObserver | undefined

function draw() {
  if (!chart) return
  const c = p.look?.ink || ink(), s = p.look?.series || series(), o = p.option(c, s)
  const axis = (a: any) => a && { axisLine: { lineStyle: { color: c.line } }, axisTick: { show: false }, axisLabel: { color: c.dim, fontSize: 11.5, hideOverlap: true }, splitLine: { lineStyle: { color: c.line } }, nameTextStyle: { color: c.dim }, ...a }
  const each = (a: any) => (Array.isArray(a) ? a.map(axis) : axis(a))
  chart.setOption({
    color: s, animationDuration: 350, textStyle: { fontFamily: getComputedStyle(document.body).fontFamily },
    ...o,
    ...(o.xAxis ? { xAxis: each(o.xAxis) } : {}), ...(o.yAxis ? { yAxis: each(o.yAxis) } : {}),
    ...(o.xAxis && !o.grid ? { grid: { left: 8, right: 16, top: o.legend ? 34 : 14, bottom: 6, containLabel: true } } : {}),
    ...(o.legend ? { legend: { top: 0, left: 0, itemWidth: 14, itemHeight: 8, icon: 'roundRect', textStyle: { color: c.dim }, ...o.legend } } : {}),
    tooltip: { backgroundColor: c.panel, borderColor: c.line, textStyle: { color: c.text, fontSize: 12.5 }, extraCssText: 'box-shadow:0 8px 24px rgb(0 0 0/14%);border-radius:8px', confine: true, ...o.tooltip },
  }, true)
}
onMounted(() => {
  chart = echarts.init(el.value!)
  if (p.group) {
    chart.group = p.group
    echarts.connect(p.group)
  }
  chart.on('click', (e) => emit('pick', e))
  draw()
  ro = new ResizeObserver(() => chart?.resize())
  ro.observe(el.value!)
})
watch(() => [p.option, p.look], draw)
watch(() => S.dark, () => requestAnimationFrame(draw))
onBeforeUnmount(() => {
  ro?.disconnect()
  chart?.dispose()
})
defineExpose({ image: () => chart?.getDataURL({ pixelRatio: 2, backgroundColor: ink().panel }) })
</script>

<template><div ref="el" :style="{ height }" /></template>
