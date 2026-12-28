<script setup lang="ts">
// Form for the parameters of one kind of channel, account … The items are in lib/forms.ts; values live in one JSON object.
import { Delete, Plus } from '@element-plus/icons-vue'
import { computed, watch } from 'vue'
import type { Row } from '../lib/api'
import type { Item } from '../lib/forms'
import Kv from './Kv.vue'
import RefSelect from './RefSelect.vue'

const p = defineProps<{ items: Item[]; ctx?: Row }>()
const model = defineModel<Row | null>()
const c = computed<Row>(() => ({ ...(model.value || {}), ...p.ctx }))
const shown = computed(() => p.items.filter((i) => !i.if || i.if(c.value)))

const read = (k: string) => k.split('.').reduce<any>((o, x) => o?.[x], model.value || {})
function write(k: string, v: any) {
  const root = structuredClone(JSON.parse(JSON.stringify(model.value || {}))), path = k.split('.')
  let o = root
  for (const x of path.slice(0, -1)) o = o[x] = typeof o[x] === 'object' && o[x] ? o[x] : {}
  const last = path[path.length - 1]
  if (v === '' || v === null || v === undefined || (Array.isArray(v) && !v.length)) delete o[last]
  else o[last] = v
  model.value = root
}
// Choices are text on the page; numbers go back as numbers.
const asText = (i: Item) => { const v = read(i.k) ?? i.d; return v === undefined || v === null ? '' : String(v) }
const choose = (i: Item, v: string) => write(i.k, v !== '' && typeof i.d === 'number' ? Number(v) : v)
const list = (i: Item) => (read(i.k) || []) as Row[]
const setCell = (i: Item, n: number, k: string, v: any) => write(i.k, list(i).map((r, x) => (x === n ? { ...r, [k]: v } : r)))
// Empty text would hide that a field still has to be filled in; defaults are shown but stored only when changed.
watch(() => p.items, () => { if (!model.value) model.value = {} }, { immediate: true })
defineExpose({ missing: () => shown.value.find((i) => i.req && [undefined, '', null].includes(read(i.k) ?? i.d))?.l })
</script>

<template>
  <div class="cfg">
    <el-form-item v-for="i in shown" :key="i.k" :label="i.t === 'bool' ? '' : $t(i.l)" :required="i.req" :class="{ wide: ['kv', 'text', 'sql', 'list', 'refs', 'picks', 'json'].includes(i.t || '') || i.k === 'url' || i.k === 'register.pattern' }">
      <el-checkbox v-if="i.t === 'bool'" :model-value="!!read(i.k)" @update:model-value="(v: any) => write(i.k, !!v || undefined)">{{ $t(i.l) }}</el-checkbox>
      <el-input-number v-else-if="i.t === 'num'" :model-value="read(i.k) ?? i.d ?? 0" controls-position="right" @update:model-value="(v: any) => write(i.k, v)" />
      <el-select v-else-if="i.t === 'pick'" :model-value="asText(i)" @update:model-value="(v: string) => choose(i, v)"><el-option v-for="[v, l] in i.o" :key="v" :value="v" :label="$t(l)" /></el-select>
      <el-checkbox-group v-else-if="i.t === 'picks' && i.o" :model-value="read(i.k) || []" @update:model-value="(v: any) => write(i.k, v)"><el-checkbox v-for="[v, l] in i.o" :key="v" :value="v">{{ $t(l) }}</el-checkbox></el-checkbox-group>
      <el-input-tag v-else-if="i.t === 'picks'" :model-value="read(i.k) || []" :placeholder="$t('输入后按回车')" @update:model-value="(v: any) => write(i.k, v)" />
      <RefSelect v-else-if="i.t === 'ref' || i.t === 'refs'" :model-value="read(i.k)" :entity="i.ref!" :multiple="i.t === 'refs'" @update:model-value="(v: any) => write(i.k, v)" />
      <Kv v-else-if="i.t === 'kv'" :model-value="read(i.k)" @update:model-value="(v: any) => write(i.k, v && Object.keys(v).length ? v : undefined)" />
      <el-input v-else-if="i.t === 'text' || i.t === 'sql'" :model-value="read(i.k)" type="textarea" :autosize="{ minRows: 3, maxRows: 12 }" :placeholder="i.ph" :class="{ mono: i.t === 'sql' }" @update:model-value="(v: string) => write(i.k, v)" />
      <div v-else-if="i.t === 'list'" class="rows">
        <div v-for="(r, n) in list(i)" :key="n" class="row">
          <template v-for="x in i.cols" :key="x.k">
            <el-input-number v-if="x.t === 'num'" :model-value="r[x.k]" :min="0" controls-position="right" :style="{ width: (x.w || 120) + 'px', flex: 'none' }" :placeholder="$t(x.l)" @update:model-value="(v: any) => setCell(i, n, x.k, v)" />
            <el-input v-else :model-value="r[x.k]" :placeholder="$t(x.l)" @update:model-value="(v: string) => setCell(i, n, x.k, v)" />
          </template>
          <el-button :icon="Delete" text :title="$t('删除')" @click="write(i.k, list(i).filter((_, x) => x !== n))" />
        </div>
        <el-button :icon="Plus" size="small" @click="write(i.k, [...list(i), {}])">{{ $t('添加') }}</el-button>
      </div>
      <el-input v-else :model-value="read(i.k) ?? i.d" :type="i.t === 'secret' ? 'password' : 'text'" :placeholder="i.ph" autocomplete="new-password" @update:model-value="(v: string) => write(i.k, v)" />
      <div v-if="i.h" class="hint">{{ $t(i.h) }}</div>
    </el-form-item>
  </div>
</template>

<style scoped>
.cfg { grid-column: 1 / -1; display: grid; grid-template-columns: 1fr 1fr; gap: 0 18px; align-items: start; }
.wide { grid-column: 1 / -1; }
.rows { width: 100%; display: grid; gap: 8px; justify-items: start; } .row { width: 100%; }
.hint { width: 100%; } .mono :deep(textarea) { font-family: var(--mono); font-size: 12.5px; }
@media (max-width: 560px) { .cfg { grid-template-columns: 1fr; } }
</style>
