<script setup lang="ts">
import { Cpu, Search, Tickets } from '@element-plus/icons-vue'
import { computed, nextTick, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { get } from '../lib/api'
import { can } from '../lib/store'
import { menu } from '../nav'

const open = defineModel<boolean>({ required: true })
const router = useRouter()
const q = ref(''), at = ref(0), box = ref<{ focus: () => void }>()
const found = ref<{ path: string; title: string; sub: string; icon: any }[]>([])
let timer = 0

watch(open, (o) => {
  if (!o) return
  q.value = ''
  at.value = 0
  void nextTick(() => box.value?.focus())
})
const pages = computed(() => {
  const k = q.value.trim().toLowerCase()
  return menu().flatMap((g) => g.items.filter((i) => !k || i.title.toLowerCase().includes(k) || g.title.toLowerCase().includes(k))
    .map((i) => ({ path: i.path, title: i.title, sub: g.title === i.title ? '' : g.title, icon: Tickets }))).slice(0, k ? 8 : 60)
})
const list = computed(() => [...found.value, ...pages.value])
watch(q, (s) => {
  at.value = 0
  clearTimeout(timer)
  if (s.trim().length < 2) {
    found.value = []
    return
  }
  timer = window.setTimeout(async () => {
    const l: any[] = []
    if (can('device:read')) for (const d of (await get('/e/device', { q: s.trim(), size: 8 })).rows) l.push({ path: '/device/' + d.id, title: d.name, sub: d.code, icon: Cpu })
    if (q.value === s) found.value = l
  }, 220)
})
function go(p?: { path: string }) {
  if (!p) return
  open.value = false
  void router.push(p.path)
}
function key(e: KeyboardEvent) {
  const n = list.value.length
  if (e.key === 'ArrowDown') at.value = (at.value + 1) % n
  else if (e.key === 'ArrowUp') at.value = (at.value + n - 1) % n
  else if (e.key === 'Enter') return go(list.value[at.value])
  else return
  e.preventDefault()
}
</script>

<template>
  <el-dialog v-model="open" width="560" top="12vh" :show-close="false" class="palette">
    <el-input ref="box" v-model="q" size="large" :prefix-icon="Search" :placeholder="$t('输入页面名称、设备名称或编号')" @keydown="key" />
    <div class="list">
      <button v-for="(p, i) in list" :key="p.path" :class="{ on: i === at }" @mousemove="at = i" @click="go(p)">
        <el-icon><component :is="p.icon" /></el-icon><span class="cut">{{ p.title }}</span><small class="cut">{{ p.sub }}</small>
      </button>
      <div v-if="!list.length" class="empty small">{{ $t('没有找到') }}</div>
    </div>
  </el-dialog>
</template>

<style scoped>
.list { max-height: 50vh; overflow: auto; margin-top: 8px; }
button { display: flex; align-items: center; gap: 10px; width: 100%; padding: 8px 12px; border: 0; border-radius: 6px; background: none; color: var(--text); font: inherit; text-align: left; cursor: pointer; }
button.on { background: var(--honey-soft); }
small { margin-left: auto; color: var(--dim); }
</style>
<style>
.palette .el-dialog__header { display: none; }
.palette.el-dialog { padding: 12px; }
</style>
