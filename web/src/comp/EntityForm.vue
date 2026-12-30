<script setup lang="ts">
// The drawer that creates or changes a row of any entity. Fields come from the server; a page replaces single fields through slots f-<name>.
import { computed, reactive, ref } from 'vue'
import { get, post, put, type Row } from '../lib/api'
import { low, t } from '../lib/i18n'
import { ent, S, type Field } from '../lib/store'
import { action, bad, ok, sure } from '../lib/ui'
import FieldInput from './FieldInput.vue'

const p = defineProps<{ entity: string; only?: string[]; hide?: string[]; width?: number; check?: (m: Row) => string | void; keep?: Row; /** Keys sent with a new row that are not fields, such as a first password. */ more?: string[] }>()
const emit = defineEmits<{ saved: [id: number, model: Row, created: boolean]; opened: [model: Row] }>()
const slots = defineSlots<Record<string, (b: any) => any>>() // a slot that shows nothing hides the field
const show = ref(false), id = ref(0), model = reactive<Row>({}), refs = ref<any>({})
let before = '{}'

const wide = new Set(['textarea', 'json', 'secretjson', 'secretmap', 'code', 'refs', 'perms', 'lines', 'images', 'image', 'file', 'cron'])
const e = computed(() => ent(p.entity))
const fields = computed(() => {
  const l = e.value.fields.filter((f) => !f.ro && (f.name !== 'deptId' || S.depts) && !p.hide?.includes(f.name) && (!p.only || p.only.includes(f.name)))
  return p.only ? p.only.map((n) => l.find((f) => f.name === n)).filter((f): f is Field => !!f) : l
})
const isWide = (f: Field) => wide.has(f.type) || f.name === 'name' || f.name === 'remark'

const empty = (f: Field) => f.def ?? (f.type === 'bool' ? false : f.type === 'num' ? (f.ref ? undefined : 0) : f.type === 'time' ? null : ['refs', 'lines', 'images', 'perms'].includes(f.type) ? [] : ['json', 'secretjson', 'secretmap'].includes(f.type) ? null : '')

async function open(row?: Row | null, preset: Row = {}) {
  id.value = row?.id || 0
  let full: Row = {}
  if (id.value) {
    const r = await get(`/e/${p.entity}/${id.value}`)
    full = r.row
    refs.value = r.refs
  }
  for (const k of Object.keys(model)) delete model[k]
  for (const f of e.value.fields) model[f.name] = id.value ? (full[f.name] ?? empty(f)) : empty(f)
  Object.assign(model, id.value ? {} : { ...p.keep, ...preset })
  before = JSON.stringify(model)
  show.value = true
  emit('opened', model)
}
const [save, busy] = action(async () => {
  for (const f of fields.value) {
    const v = model[f.name]
    if (f.req && (v === '' || v === null || v === undefined || (f.ref && !v) || (Array.isArray(v) && !v.length))) return bad(t('请填写{0}', f.label))
  }
  const msg = p.check?.(model)
  if (msg) return bad(msg)
  const old = JSON.parse(before), out: Row = {}
  for (const f of e.value.fields) {
    if (f.ro || (id.value && (f.fixed || JSON.stringify(model[f.name]) === JSON.stringify(old[f.name])))) continue
    out[f.name] = model[f.name] ?? (f.ref ? 0 : null)
  }
  if (!id.value) for (const k of p.more || []) if (model[k]) out[k] = model[k]
  let to = id.value
  if (to) await put(`/e/${p.entity}/${to}`, out)
  else to = (await post(`/e/${p.entity}`, out)).id
  before = JSON.stringify(model)
  show.value = false
  ok()
  emit('saved', to, { ...model }, !id.value)
})
async function close(done: () => void) {
  if (JSON.stringify(model) === before || (await sure(t('改动还没有保存，确定关闭吗？'), t('不保存')))) done()
}
defineExpose({ open, model, save })
</script>

<template>
  <el-drawer v-model="show" :size="`min(100vw, ${width || 620}px)`" :before-close="close" destroy-on-close :title="(id ? $t('修改') : $t('新增')) + ' ' + low(e.one)" append-to-body>
    <el-form label-position="top" class="grid" @submit.prevent="save">
      <slot name="top" :model="model" :id="id" />
      <template v-for="f in fields" :key="f.name">
        <slot v-if="slots['f-' + f.name]" :name="'f-' + f.name" :model="model" :field="f" :id="id" :refs="refs" />
        <el-form-item v-else :label="f.label" :required="f.req" :class="{ wide: isWide(f) }">
          <FieldInput v-model="model[f.name]" :field="f" :row="model" :refs="refs" :disabled="f.fixed && !!id" />
          <div v-if="f.hint" class="hint">{{ f.hint }}</div>
        </el-form-item>
      </template>
      <slot name="bottom" :model="model" :id="id" />
    </el-form>
    <template #footer>
      <slot name="footer" :model="model" :id="id" />
      <el-button @click="close(() => (show = false))">{{ $t('取消') }}</el-button><el-button type="primary" :loading="busy" @click="save">{{ $t('保存') }}</el-button>
    </template>
  </el-drawer>
</template>

<style scoped>
.grid { display: grid; grid-template-columns: 1fr 1fr; gap: 0 18px; align-items: start; }
.grid > :deep(.wide) { grid-column: 1 / -1; }
.grid :deep(.el-form-item) { min-width: 0; }
@media (max-width: 560px) { .grid { grid-template-columns: 1fr; } }
</style>
