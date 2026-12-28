<script setup lang="ts">
// Drop-down for a row of another table; searches on the server once there are many rows.
import { ref, watch } from 'vue'
import { get, type Row } from '../lib/api'

const p = withDefaults(defineProps<{ entity: string; multiple?: boolean; filter?: Row; placeholder?: string; disabled?: boolean; clearable?: boolean; names?: Record<string, string>; size?: any }>(), { clearable: true })
const model = defineModel<any>()
const emit = defineEmits<{ pick: [row: Row | undefined] }>()
const list = ref<Row[]>([]), loading = ref(false)
let full = false, had = false, timer = 0

const query = () => Object.fromEntries(Object.entries(p.filter || {}).map(([k, v]) => ['f.' + k, v]))
const ids = () => (p.multiple ? model.value || [] : model.value ? [model.value] : []) as number[]

async function load(q = '') {
  loading.value = true
  try {
    const l = await get<Row[]>(`/e/${p.entity}/options`, { q, ...query() })
    if (!q) full = l.length < 500
    // Chosen rows have to stay in the list, or the box would show their numbers.
    const keep = list.value.filter((x) => ids().includes(x.id) && !l.some((y) => y.id === x.id))
    list.value = [...keep, ...l]
    had = true
  } finally {
    loading.value = false
  }
}
async function names() {
  const miss = ids().filter((i) => i && !list.value.some((x) => x.id === i))
  if (!miss.length) return
  const known = miss.filter((i) => p.names?.[i]).map((i) => ({ id: i, label: p.names![i] }))
  const rest = miss.filter((i) => !p.names?.[i])
  list.value = [...list.value, ...known, ...(rest.length ? await get<Row[]>(`/e/${p.entity}/options`, { ids: rest.join(',') }) : [])]
}
watch(model, names, { immediate: true })
watch(() => JSON.stringify(p.filter), () => {
  had = false
  list.value = []
  void names()
})
function search(q: string) {
  clearTimeout(timer)
  timer = window.setTimeout(() => void load(q), full ? 0 : 250)
}
const extra = (o: Row) => o.code || o.key || o.username || ''
function change(v: any) {
  emit('pick', p.multiple ? undefined : list.value.find((x) => x.id === v))
}
</script>

<template>
  <el-select
    v-model="model" :multiple="multiple" :disabled="disabled" :clearable="clearable" filterable remote :remote-method="search" :loading="loading && !list.length" :size="size"
    :placeholder="placeholder || $t('请选择')" :value-on-clear="0" :empty-values="[0, '', undefined, null]" collapse-tags :max-collapse-tags="4" collapse-tags-tooltip remote-show-suffix style="width: 100%"
    @visible-change="(o: boolean) => o && !had && load()" @change="change"
  >
    <el-option v-for="o in list" :key="o.id" :value="o.id" :label="o.label || '#' + o.id">
      <span>{{ o.label }}</span><small v-if="extra(o) && extra(o) !== o.label" class="extra">{{ extra(o) }}</small>
    </el-option>
  </el-select>
</template>

<style scoped>.extra { float: right; margin-left: 24px; color: var(--faint); }</style>
