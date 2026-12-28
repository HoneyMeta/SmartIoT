<script setup lang="ts">
// The picture of the sign-in page: cells of a comb that report in, one wave after another.
import { onBeforeUnmount, onMounted, ref } from 'vue'

const el = ref<HTMLCanvasElement>()
let frame = 0, ro: ResizeObserver | undefined

onMounted(() => {
  const c = el.value!, g = c.getContext('2d')!
  const still = matchMedia('(prefers-reduced-motion: reduce)').matches
  const R = 26, W = R * Math.sqrt(3), H = R * 1.5
  let cells: { x: number; y: number; d: number; r: number }[] = [], w = 0, h = 0
  const size = () => {
    const k = devicePixelRatio || 1
    w = c.clientWidth
    h = c.clientHeight
    c.width = w * k
    c.height = h * k
    g.setTransform(k, 0, 0, k, 0, 0)
    cells = []
    const cx = w * 0.72, cy = h * 0.4
    for (let j = -1; j * H < h + R; j++) {
      for (let i = -1; i * W < w + W; i++) {
        const x = i * W + (j % 2 ? W / 2 : 0), y = j * H, d = Math.hypot(x - cx, y - cy)
        // The comb gets thinner towards the edge, so that it looks grown, not printed.
        const r = Math.abs(Math.sin(i * 127.1 + j * 311.7) * 43758.5) % 1
        if (r > d / Math.max(w, h) / 0.62 - 0.12) cells.push({ x, y, d, r })
      }
    }
    if (still) draw(2600)
  }
  const draw = (at: number) => {
    g.clearRect(0, 0, w, h)
    const s = at / 1000
    for (const p of cells) {
      const born = Math.min(1, Math.max(0, (s - p.d / 700) * 1.6))
      if (!born) continue
      const wave = Math.max(0, Math.sin(s * 0.9 - p.d / 130 + p.r * 1.2)) ** 10
      const lit = p.r > 0.62 ? wave : wave * 0.15
      g.beginPath()
      for (let a = 0; a < 6; a++) {
        const t = (Math.PI / 3) * a + Math.PI / 6, q = R - 3
        g.lineTo(p.x + Math.cos(t) * q, p.y + Math.sin(t) * q)
      }
      g.closePath()
      g.fillStyle = `rgba(242,163,27,${(0.035 + lit * 0.75) * born})`
      g.fill()
      g.strokeStyle = `rgba(169,188,198,${0.2 * born})`
      g.stroke()
      if (p.r > 0.62) {
        g.beginPath()
        g.arc(p.x, p.y, 2.2, 0, 7)
        g.fillStyle = lit > 0.35 ? '#10212b' : `rgba(242,163,27,${0.65 * born})`
        g.fill()
      }
    }
  }
  const loop = (at: number) => {
    draw(at)
    frame = requestAnimationFrame(loop)
  }
  ro = new ResizeObserver(size)
  ro.observe(c)
  size()
  if (!still) frame = requestAnimationFrame(loop)
})
onBeforeUnmount(() => {
  cancelAnimationFrame(frame)
  ro?.disconnect()
})
</script>

<template><canvas ref="el" aria-hidden="true" /></template>

<style scoped>canvas { width: 100%; height: 100%; display: block; }</style>
