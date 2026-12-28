<script setup lang="ts">
// Schedule in five fields (minute hour day month weekday), built from everyday choices.
import { computed, ref, watch } from 'vue'

const model = defineModel<string>()
const kinds = { never: '不定时', every: '每隔几分钟', hour: '每小时', day: '每天', week: '每周', month: '每月', custom: '自己写' }
type Kind = keyof typeof kinds
const p = defineProps<{ optional?: boolean }>()
const kind = ref<Kind>('day'), n = ref(5), m = ref(0), h = ref(8), dows = ref<number[]>([1]), dom = ref(1), raw = ref('')

function parse(s: string) {
  const a = s.trim().split(/\s+/)
  raw.value = s
  const is = (x: string) => /^\d+$/.test(x)
  if (!s) return (kind.value = p.optional ? 'never' : 'day')
  if (a.length !== 5) return (kind.value = 'custom')
  const [mi, ho, d, mo, w] = a
  if (/^\*\/\d+$/.test(mi) && ho === '*' && d === '*' && mo === '*' && w === '*') { n.value = +mi.slice(2); return (kind.value = 'every') }
  if (!is(mi) || mo !== '*') return (kind.value = 'custom')
  m.value = +mi
  if (ho === '*' && d === '*' && w === '*') return (kind.value = 'hour')
  if (!is(ho)) return (kind.value = 'custom')
  h.value = +ho
  if (d === '*' && w === '*') return (kind.value = 'day')
  if (d === '*' && /^\d(,\d)*$/.test(w)) { dows.value = w.split(',').map((x) => +x || 7); return (kind.value = 'week') }
  if (w === '*' && is(d)) { dom.value = +d; return (kind.value = 'month') }
  return (kind.value = 'custom')
}
const text = computed(() => {
  switch (kind.value) {
    case 'never': return ''
    case 'every': return `*/${n.value} * * * *`
    case 'hour': return `${m.value} * * * *`
    case 'day': return `${m.value} ${h.value} * * *`
    case 'week': return `${m.value} ${h.value} * * ${[...dows.value].sort().map((x) => x % 7).join(',') || '1'}`
    case 'month': return `${m.value} ${h.value} ${dom.value} * *`
    default: return raw.value
  }
})
parse(model.value || '')
watch(model, (s) => (s || '') !== text.value && parse(s || ''))
watch(text, (s) => (model.value = s), { immediate: true })
const at = computed({ get: () => `${String(h.value).padStart(2, '0')}:${String(m.value).padStart(2, '0')}`, set: (s: string) => { if (s) [h.value, m.value] = s.split(':').map(Number) } })
const names = ['周一', '周二', '周三', '周四', '周五', '周六', '周日']
</script>

<template>
  <div class="row wrap">
    <el-select v-model="kind" style="width: 130px"><el-option v-for="(l, k) in kinds" v-show="k !== 'never' || optional" :key="k" :value="k" :label="$t(l)" /></el-select>
    <template v-if="kind === 'every'"><el-input-number v-model="n" :min="1" :max="59" controls-position="right" style="width: 100px" />{{ $t('分钟') }}</template>
    <template v-else-if="kind === 'hour'">{{ $t('第') }}<el-input-number v-model="m" :min="0" :max="59" controls-position="right" style="width: 100px" />{{ $t('分钟') }}</template>
    <template v-else-if="kind !== 'custom' && kind !== 'never'">
      <el-checkbox-group v-if="kind === 'week'" v-model="dows" size="small"><el-checkbox-button v-for="(d, i) in names" :key="d" :value="i + 1">{{ $t(d) }}</el-checkbox-button></el-checkbox-group>
      <el-select v-if="kind === 'month'" v-model="dom" style="width: 90px"><el-option v-for="i in 31" :key="i" :value="i" :label="$t('{0} 日', i)" /></el-select>
      <el-time-picker v-model="at" format="HH:mm" value-format="HH:mm" :clearable="false" style="width: 110px" />
    </template>
    <el-input v-else-if="kind === 'custom'" v-model="raw" class="mono grow" placeholder="0 8 * * 1-5" />
  </div>
  <div v-if="kind === 'custom'" class="hint">{{ $t('五段：分 时 日 月 周。例如 0 8 * * 1-5 是工作日早上 8 点。') }}</div>
</template>
