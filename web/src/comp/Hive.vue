<script setup lang="ts">
// Every device is one cell of the comb, coloured by its state. The eye finds the dark or red cells at once, among hundreds.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

export interface Cell { id: number; name: string; state: string; alarm?: boolean; sub?: string }
const p = defineProps<{ cells: Cell[] }>()
const emit = defineEmits<{ pick: [c: Cell] }>()
const box = ref<HTMLElement>(), w = ref(800), at = ref<{ c: Cell; x: number; y: number }>()
let ro: ResizeObserver | undefined
onMounted(() => {
  ro = new ResizeObserver(() => (w.value = box.value?.clientWidth || 800))
  ro.observe(box.value!)
})
onBeforeUnmount(() => ro?.disconnect())
// The largest cells that fit into about 280 pixels of height.
const R = computed(() => {
  for (let r = 36; r > 9; r--) {
    const n = Math.max(1, Math.floor((w.value - (r * 1.732) / 2) / (r * 1.732)))
    if (Math.ceil(p.cells.length / (n - 0.5)) * r * 1.5 + r / 2 <= 280) return r
  }
  return 9
})
const grid = computed(() => {
  const r = R.value, W = r * Math.sqrt(3), H = r * 1.5, n = Math.max(1, Math.floor((w.value - W / 2) / W)), out: { c: Cell; x: number; y: number }[] = []
  // Rows shift by half a cell, so the odd ones hold one less.
  let i = 0, row = 0
  while (i < p.cells.length) {
    for (let k = 0; k < n - (row % 2 ? 1 : 0) && i < p.cells.length; k++, i++) out.push({ c: p.cells[i], x: W / 2 + k * W + (row % 2 ? W / 2 : 0), y: r + row * H })
    row++
    if (row > 400) break
  }
  return { list: out, h: r * 2 + Math.max(0, row - 1) * H }
})
const hex = computed(() => {
  const r = R.value - (R.value > 14 ? 2 : 1.2)
  return Array.from({ length: 6 }, (_, a) => `${(Math.cos((Math.PI / 3) * a + Math.PI / 6) * r).toFixed(1)},${(Math.sin((Math.PI / 3) * a + Math.PI / 6) * r).toFixed(1)}`).join(' ')
})
</script>

<template>
  <div ref="box" class="hive" @mouseleave="at = undefined">
    <svg :width="w" :height="grid.h" role="list">
      <a v-for="g in grid.list" :key="g.c.id" role="listitem" tabindex="0" :transform="`translate(${g.x} ${g.y})`" :class="[g.c.state, { alarm: g.c.alarm }]" :aria-label="g.c.name + ' ' + (g.c.sub || g.c.state)"
        @mouseenter="at = g" @focus="at = g" @blur="at = undefined" @click="emit('pick', g.c)" @keydown.enter="emit('pick', g.c)">
        <polygon :points="hex" />
        <text v-if="R > 20" dy="4">{{ g.c.name.slice(0, R > 25 ? 3 : 2) }}</text>
      </a>
    </svg>
    <div v-if="at" class="tip" :style="{ left: Math.min(at.x, w - 90) + 'px', top: at.y - R - 6 + 'px' }"><b>{{ at.c.name }}</b><span>{{ at.c.sub }}</span></div>
  </div>
</template>

<style scoped>
.hive { position: relative; }
svg { display: block; overflow: visible; }
a { cursor: pointer; outline: none; }
polygon { fill: var(--never); stroke: transparent; stroke-width: 2; transition: transform .15s, fill .3s; }
.online polygon { fill: var(--on); } .offline polygon { fill: var(--off); } .disabled polygon { fill: none; stroke: var(--never); }
.alarm polygon { fill: var(--bad); animation: beat 1.6s ease-in-out infinite; }
a:hover polygon, a:focus-visible polygon { transform: scale(1.14); stroke: var(--honey); }
text { fill: #fff; font-size: 11px; text-anchor: middle; pointer-events: none; }
.never text, .disabled text { fill: var(--dim); }
@keyframes beat { 50% { fill-opacity: .55; } }
.tip { position: absolute; transform: translate(-50%, -100%); padding: 6px 10px; border-radius: 7px; background: var(--ink); color: #fff; font-size: 12.5px; white-space: nowrap; pointer-events: none; z-index: 5; }
.tip span { margin-left: 8px; opacity: .75; }
</style>
