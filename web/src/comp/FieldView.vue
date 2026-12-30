<script setup lang="ts">
// Shows one value of a table row.
import { computed } from 'vue'
import { cronText, pretty, size, time } from '../lib/fmt'
import { opts, S, type Field } from '../lib/store'
import Tone from './Tone.vue'

const p = defineProps<{ field: Field; value: any; refs?: Record<string, Record<string, string>>; full?: boolean }>()
const name = (id: any) => p.refs?.[p.field.ref!]?.[id] ?? (id ? '#' + id : '')
const stateful = /state|status|level|priority/
const kind = computed(() => (p.field.enum ? (stateful.test(p.field.enum) || p.field.enum === 'cmd_status' ? 'tone' : 'enum') : p.field.type))
const enumText = computed(() => opts(p.field.enum!).find((o) => o.value === p.value)?.label ?? p.value)
const dict = computed(() => S.dicts[p.field.name]?.find((o) => o.value === p.value)?.label)
</script>

<template>
  <Tone v-if="kind === 'tone' && value" :of="field.enum" :v="value" />
  <template v-else-if="kind === 'enum'">{{ enumText }}</template>
  <template v-else-if="kind === 'bool'"><Tone :v="!!value" :text="value ? $t('是') : $t('否')" /></template>
  <span v-else-if="kind === 'time'" :title="time(value)" class="nw">{{ time(value, full) }}</span>
  <template v-else-if="kind === 'size'">{{ size(value) }}</template>
  <span v-else-if="kind === 'cron'" :title="value">{{ cronText(value) }}</span>
  <template v-else-if="kind === 'refs'">{{ (value || []).map(name).join('、') }}</template>
  <template v-else-if="field.ref">{{ name(value) }}</template>
  <el-image v-else-if="kind === 'image' && value" :src="value" fit="cover" style="width: 40px; height: 40px; border-radius: 6px" :preview-src-list="[value]" preview-teleported />
  <div v-else-if="kind === 'images'" class="row wrap"><el-image v-for="(u, i) in value || []" :key="u" :src="u" fit="cover" style="width: 60px; height: 60px; border-radius: 6px" :preview-src-list="value" :initial-index="i" preview-teleported /></div>
  <span v-else-if="kind === 'color' && value" class="row"><i :style="{ background: value }" class="chip" />{{ value }}</span>
  <template v-else-if="kind === 'json' || kind === 'secretjson' || kind === 'secretmap' || kind === 'code'"><pre v-if="full && value">{{ pretty(value) }}</pre><code v-else-if="value">{{ typeof value === 'string' ? value : JSON.stringify(value) }}</code></template>
  <a v-else-if="kind === 'file' && value" :href="value" target="_blank" rel="noopener">{{ $t('下载') }}</a>
  <ul v-else-if="kind === 'lines'" class="lines"><li v-for="l in value || []" :key="l">{{ l }}</li></ul>
  <template v-else>{{ dict ?? value }}</template>
</template>

<style scoped>
.nw { white-space: nowrap; }
.chip { width: 14px; height: 14px; border-radius: 4px; }
.lines { margin: 0; padding-left: 18px; }
</style>
