<script setup lang="ts">
// List of any entity: search, filters, sorting, paging, create, change, delete, import, export. Pages add columns and actions through slots.
import { Delete, Download, MoreFilled, Plus, Refresh, Search, Upload } from '@element-plus/icons-vue'
import { computed, getCurrentInstance, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { del, download, get, post, send, type Row } from '../lib/api'
import { low, t } from '../lib/i18n'
import { ent, opts, type Field } from '../lib/store'
import { action, ok, show, sure } from '../lib/ui'
import EntityForm from './EntityForm.vue'
import RecycleBin from './RecycleBin.vue'
import FieldView from './FieldView.vue'
import RefSelect from './RefSelect.vue'

const p = withDefaults(defineProps<{
  entity: string
  /** Conditions the user cannot remove; also the presets of new rows. */
  fixed?: Row
  cols?: string[]; hide?: string[]; filters?: string[]; formHide?: string[]; formOnly?: string[]; formWidth?: number
  check?: (m: Row) => string | void
  noAdd?: boolean; noEdit?: boolean; noDelete?: boolean; bare?: boolean; tree?: boolean; actionWidth?: number; addText?: string; sort?: string; more?: string[]
}>(), {})
const emit = defineEmits<{ open: [row: Row]; saved: [id: number, model: Row, created: boolean]; loaded: [rows: Row[]]; formOpened: [model: Row] }>()
defineOptions({ inheritAttrs: false })
const opens = !!getCurrentInstance()?.vnode.props?.onOpen
const slots = defineSlots<Record<string, (b: any) => any>>(), route = useRoute(), router = useRouter()

const e = computed(() => ent(p.entity))
const by = (n: string) => e.value.fields.find((f) => f.name === n)
const has = (op: string) => e.value.ops.includes(op)
const cols = computed(() => (p.cols ? p.cols.map((n) => by(n) || ({ name: n, label: '', type: 'str' } as Field)) : e.value.fields.filter((f) => f.list)).filter((f) => !p.hide?.includes(f.name) && !(f.name in (p.fixed || {}))))
const main = computed(() => cols.value.find((f) => ['name', 'title', 'no', 'code'].includes(f.name))?.name)
const filters = computed(() => (p.filters ? p.filters.map(by).filter((f): f is Field => !!f) : cols.value.filter((f) => (f.enum && opts(f.enum).length > 1) || (f.ref && f.type === 'num')).slice(0, 4)))
const searchable = computed(() => e.value.fields.some((f) => f.search))
const hasTime = computed(() => !e.value.base && !!by('createdAt'))

const q = ref(''), f = reactive<Row>({}), range = ref<[string, string] | null>(null), order = ref(p.sort || '')
const page = ref(1), size = ref(+(localStorage.getItem('size') || 20)), total = ref(0), rows = ref<Row[]>([]), refs = ref<Record<string, Record<string, string>>>({})
const narrow = matchMedia('(max-width: 760px)').matches
const loading = ref(false), picked = ref<Row[]>([]), only = ref((route.query.id as string) || '')
// Links from other pages may preset filters: /devices?state=offline.
for (const [k, v] of Object.entries(route.query)) if (k !== 'id' && v && by(k)) f[k] = by(k)!.type === 'num' ? Number(v) : String(v)
// Slots meant for the form are handed on.
const formSlots = computed(() => Object.keys(slots).filter((n) => /^(f-|top$|bottom$|footer$)/.test(n)))
const form = ref<InstanceType<typeof EntityForm>>()
let seq = 0

const params = () => {
  const o: Row = { q: q.value.trim(), sort: order.value }
  for (const [k, v] of Object.entries({ ...f, ...p.fixed })) if (v !== '' && v !== undefined && v !== null && v !== 0) o['f.' + k] = v
  if (range.value) { o['f.createdAt.from'] = range.value[0]; o['f.createdAt.to'] = range.value[1] }
  if (only.value) o['f.id'] = only.value
  return o
}
async function reload(back = false) {
  const n = ++seq
  if (back) page.value = 1
  loading.value = true
  try {
    const r = await get(`/e/${p.entity}`, { ...params(), page: p.tree ? 1 : page.value, size: p.tree ? 1000 : size.value })
    if (n !== seq) return
    total.value = r.total
    refs.value = r.refs
    rows.value = p.tree && !q.value ? nest(r.rows) : r.rows
    if (!r.rows.length && page.value > 1) {
      page.value = Math.max(1, Math.ceil(r.total / size.value))
      if (r.total) void reload()
    }
    emit('loaded', r.rows)
  } catch (x) {
    show(x)
  } finally {
    if (n === seq) loading.value = false
  }
}
function nest(l: Row[]) {
  const m = new Map(l.map((x) => [x.id, x])), top: Row[] = []
  for (const x of l) {
    const up = m.get(x.parentId)
    if (up && up !== x) (up.children ||= []).push(x)
    else top.push(x)
  }
  return top
}
let timer = 0
watch(q, () => {
  clearTimeout(timer)
  timer = window.setTimeout(() => void reload(true), 300)
})
watch([f, range], () => void reload(true))
watch(() => JSON.stringify(p.fixed), () => void reload(true))
watch(size, (n) => localStorage.setItem('size', String(n)))
onMounted(() => void reload())
function onSort(s: { prop: string; order: string | null }) {
  order.value = s.order ? (s.order === 'descending' ? '-' : '') + s.prop : p.sort || ''
  void reload(true)
}
function all() {
  only.value = ''
  void router.replace({ query: { ...route.query, id: undefined } })
  void reload(true)
}

// A heading stays on one line: a Chinese character takes 14 px, a letter about half of that; 48 px are for the padding and the sort arrows.
const wide = (s: string) => [...s].reduce((n, c) => n + (c.charCodeAt(0) > 255 ? 14 : 7.4), 0)
const width = (f: Field) => {
  const w = f.type === 'time' ? 142 : f.type === 'bool' ? 84 : f.type === 'num' && !f.ref ? 100 : f.enum ? Math.max(118, 62 + Math.max(...opts(f.enum).map((o) => wide(o.label)))) : 0
  return w ? Math.ceil(Math.max(w, 48 + wide(f.label))) : undefined
}
const min = (f: Field) => Math.ceil(Math.max(f.name === main.value ? 170 : f.type === 'json' ? 200 : 128, 48 + wide(f.label)))
const canEdit = computed(() => has('u') && !p.noEdit), canDelete = computed(() => has('d') && !p.noDelete)
const aw = computed(() => p.actionWidth || 24 + (slots.actions ? 100 : 0) + (canEdit.value ? 48 : 0) + (canDelete.value ? 48 : 0))

const add = (preset: Row = {}) => form.value!.open(null, { ...p.fixed, ...preset })
const edit = (r: Row) => form.value!.open(r)
const recyclable = computed(() => ['device', 'product', 'scene'].includes(p.entity))
async function remove(r: Row) {
  if (!(await sure(recyclable.value ? t('将“{0}”移入回收站？', r[main.value || ''] || '#' + r.id) : t('确定删除“{0}”吗？删除后不能恢复。', r[main.value || ''] || '#' + r.id), t('删除')))) return
  await del(`/e/${p.entity}/${r.id}`)
  ok(t('已删除'))
  void reload()
}
async function removeAll() {
  if (!(await sure(recyclable.value ? t('将选中的 {0} 条移入回收站？', picked.value.length) : t('确定删除选中的 {0} 条吗？删除后不能恢复。', picked.value.length), t('删除')))) return
  await post(`/e/${p.entity}/delete`, { ids: picked.value.map((r) => r.id) })
  ok(t('已删除'))
  void reload()
}
function done(id: number, m: Row, created: boolean) {
  void reload()
  emit('saved', id, m, created)
}

const [xlsx, exporting] = action(async () => download(`/e/${p.entity}/export`, params()))
const importing = ref(false), result = ref<{ ok: number; failed: { row: number; error: string }[] }>()
const file = ref<HTMLInputElement>()
const [bring, sending] = action(async (ev: Event) => {
  const el = ev.target as HTMLInputElement, d = new FormData()
  if (!el.files?.[0]) return
  d.append('file', el.files[0])
  el.value = ''
  result.value = await (await send('POST', `/e/${p.entity}/import`, d)).json()
  void reload(true)
})
defineExpose({ reload, add, edit, rows, picked, total })
</script>

<template>
  <div :class="{ page: !bare }">
    <slot name="before" />
    <section class="panel">
      <div class="bar">
        <el-input v-if="searchable" v-model="q" :prefix-icon="Search" clearable :placeholder="$t('搜索')" style="width: 210px" />
        <template v-for="x in filters" :key="x.name">
          <el-select v-if="x.enum" v-model="f[x.name]" clearable :placeholder="x.label" style="width: 136px"><el-option v-for="o in opts(x.enum)" :key="o.value" :value="o.value" :label="o.label" /></el-select>
          <el-select v-else-if="x.type === 'bool'" v-model="f[x.name]" clearable :placeholder="x.label" style="width: 120px"><el-option value="true" :label="x.label + '：' + $t('是')" /><el-option value="false" :label="x.label + '：' + $t('否')" /></el-select>
          <div v-else style="width: 160px"><RefSelect v-model="f[x.name]" :entity="x.ref!" :placeholder="x.label" /></div>
        </template>
        <el-date-picker v-if="hasTime" v-model="range" type="datetimerange" value-format="YYYY-MM-DDTHH:mm:ssZ" format="MM-DD HH:mm" :start-placeholder="$t('开始时间')" :end-placeholder="$t('结束时间')" style="width: 270px; flex: none" />
        <slot name="filters" :f="f" />
        <el-tag v-if="only" closable type="warning" @close="all">{{ $t('只看编号 {0}', only) }}</el-tag>
        <span class="grow" />
        <slot name="batch" :rows="picked" :reload="reload" />
        <el-button v-if="canDelete && picked.length" type="danger" plain :icon="Delete" @click="removeAll">{{ $t('删除 {0} 条', picked.length) }}</el-button>
        <slot name="tools" :reload="reload" />
        <RecycleBin v-if="canDelete && recyclable && !bare" :key="entity" :entity="entity" :restore="has('c')" @changed="reload()" />
        <el-button v-if="has('c') && !noAdd" type="primary" :icon="Plus" @click="add()">{{ addText || $t('新增') }}</el-button>
        <el-button :icon="Refresh" :title="$t('刷新')" @click="reload()" />
        <el-dropdown v-if="has('x') || has('i')" trigger="click">
          <el-button :icon="MoreFilled" :title="$t('更多')" :loading="exporting" />
          <template #dropdown><el-dropdown-menu>
            <el-dropdown-item v-if="has('x')" :icon="Download" @click="xlsx">{{ $t('导出 Excel') }}</el-dropdown-item>
            <el-dropdown-item v-if="has('i')" :icon="Upload" @click="((result = undefined), (importing = true))">{{ $t('从 Excel 导入') }}</el-dropdown-item>
            <slot name="more" />
          </el-dropdown-menu></template>
        </el-dropdown>
      </div>
      <el-table v-loading="loading" :data="rows" row-key="id" :default-expand-all="tree" @selection-change="(l: Row[]) => (picked = l)" @sort-change="onSort">
        <el-table-column v-if="canDelete || slots.batch" type="selection" width="42" />
        <el-table-column v-for="c in cols" :key="c.name" :prop="c.name" :label="c.label" :width="width(c)" :min-width="min(c)" :sortable="tree || c.type === 'json' || c.type === 'refs' ? false : 'custom'" show-overflow-tooltip>
          <template #default="{ row }">
            <slot :name="'c-' + c.name" :row="row" :value="row[c.name]" :refs="refs">
              <button v-if="c.name === main && opens" class="link" @click="emit('open', row)">{{ row[c.name] || '#' + row.id }}</button>
              <button v-else-if="c.name === main && canEdit" class="link" @click="edit(row)">{{ row[c.name] || '#' + row.id }}</button>
              <FieldView v-else :field="c" :value="row[c.name]" :refs="refs" />
            </slot>
          </template>
        </el-table-column>
        <slot name="cols" />
        <el-table-column v-if="canEdit || canDelete || slots.actions" :width="aw" :fixed="narrow ? false : 'right'" align="right">
          <template #default="{ row }">
            <div class="acts"><slot name="actions" :row="row" :reload="reload" />
              <button v-if="canEdit" class="link" @click="edit(row)">{{ $t('修改') }}</button><button v-if="canDelete" class="link red" @click="remove(row)">{{ $t('删除') }}</button></div>
          </template>
        </el-table-column>
        <template #empty>
          <slot name="empty"><div class="empty">{{ q || only || Object.values(f).some(Boolean) || range ? $t('没有符合条件的记录') : $t('还没有{0}', low(e.label)) }}</div></slot>
        </template>
      </el-table>
      <div v-if="!tree" class="foot"><el-pagination v-model:current-page="page" v-model:page-size="size" :total="total" :page-sizes="[20, 50, 100, 200]" layout="total, sizes, prev, pager, next" background size="small" @change="reload()" /></div>
    </section>
    <EntityForm ref="form" :entity="entity" :hide="[...(formHide || []), ...Object.keys(fixed || {})]" :only="formOnly" :width="formWidth" :check="check" :more="more" @saved="done" @opened="(m) => emit('formOpened', m)">
      <template v-for="n in formSlots" :key="n" #[n]="b"><slot :name="n" v-bind="b || {}" /></template>
    </EntityForm>
    <el-dialog v-model="importing" :title="$t('导入{0}', low(e.label))" width="520">
      <ol class="steps">
        <li>{{ $t('下载模板，按表头填写。') }}<el-button link type="primary" @click="download(`/e/${entity}/template`)">{{ $t('下载模板') }}</el-button></li>
        <li>{{ $t('选择填好的 Excel 文件，一次最多 10000 行。') }}</li>
      </ol>
      <input ref="file" type="file" accept=".xlsx" hidden @change="bring" />
      <el-button type="primary" :icon="Upload" :loading="sending" @click="file!.click()">{{ $t('选择文件') }}</el-button>
      <template v-if="result">
        <el-alert :type="result.failed.length ? 'warning' : 'success'" :closable="false" show-icon :title="$t('成功 {0} 条，失败 {1} 条', result.ok, result.failed.length)" style="margin-top: 14px" />
        <el-table v-if="result.failed.length" :data="result.failed" size="small" max-height="260"><el-table-column prop="row" :label="$t('行')" width="70" /><el-table-column prop="error" :label="$t('原因')" /></el-table>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.bar { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding: 12px 14px; }
.bar :deep(.el-button + .el-button) { margin-left: 0; }
.acts { display: flex; justify-content: flex-end; gap: 12px; white-space: nowrap; font-size: 13.5px; }
.red { color: var(--bad); }
.foot { padding: 12px 14px; display: flex; justify-content: flex-end; }
.steps { margin: 0 0 14px; padding-left: 20px; line-height: 2; }
</style>
