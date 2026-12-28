<script setup lang="ts">
// Thing model of a product: properties, services, events. Nothing is stored until "save".
import { Bottom, Delete, Document, Plus, Top } from '@element-plus/icons-vue'
import { computed, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import Code from '../../comp/Code.vue'
import PropForm from '../../comp/PropForm.vue'
import PropTable from '../../comp/PropTable.vue'
import Tone from '../../comp/Tone.vue'
import { del, get, post, put, type Row } from '../../lib/api'
import { t } from '../../lib/i18n'
import { opts } from '../../lib/store'
import { propTypes, rawTSL as tslOf, type Prop, type TSL } from '../../lib/tsl'
import { action, bad, ok, sure } from '../../lib/ui'

const p = defineProps<{ product: Row; readonly?: boolean }>()
const emit = defineEmits<{ saved: [] }>()
const m = ref<TSL>(tslOf(undefined)), base = ref(''), kind = ref<'properties' | 'services' | 'events'>('properties')
function reset() {
  m.value = JSON.parse(JSON.stringify(tslOf(p.product.tsl)))
  base.value = JSON.stringify(m.value)
}
watch(() => p.product.id + '.' + p.product.tslVer, reset, { immediate: true })
const dirty = computed(() => JSON.stringify(m.value) !== base.value)
onBeforeRouteLeave(async () => !dirty.value || (await sure(t('物模型的改动还没有保存，确定离开吗？'), t('不保存'))))

const list = computed(() => m.value[kind.value] as any[])
const form = ref<InstanceType<typeof PropForm>>()
let at = -1
const item = reactive({ show: false, m: {} as any })
function open(i: number) {
  at = i
  if (kind.value === 'properties') return form.value!.open(i < 0 ? undefined : m.value.properties[i])
  item.m = i < 0 ? { id: '', name: '', level: 'info', input: [], output: [] } : JSON.parse(JSON.stringify(list.value[i]))
  item.show = true
}
function done(x: any) {
  if (at < 0) list.value.push(x)
  else list.value[at] = x
}
function doneItem() {
  const x = item.m
  if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(x.id)) return bad(t('标识要以字母或下划线开头，只能有字母、数字、下划线'))
  if (list.value.some((y, i) => y.id === x.id && i !== at)) return bad(t('标识“{0}”已经有了', x.id))
  if (!x.name) return bad(t('请填写{0}', t('名称')))
  for (const k of ['input', 'output']) if (!x[k]?.length) delete x[k]
  if (kind.value === 'services') delete x.level
  item.show = false
  done(x)
}
const move = (i: number, d: number) => { const l = list.value; [l[i], l[i + d]] = [l[i + d], l[i]] }
const remove = async (i: number) => { if (kind.value !== 'properties' || (await sure(t('删除属性“{0}”后，它的历史数据就看不到了。', list.value[i].name), t('删除')))) list.value.splice(i, 1) }
const [save, busy] = action(async () => {
  const r = await put(`/product/${p.product.id}/tsl?version=${p.product.tslVer || 0}`, m.value)
  ok()
  if (r.changed?.length) bad(t('这些属性换了数据类型，新旧历史会混在一起：{0}', r.changed.join('、')))
  emit('saved')
})
const library = reactive({ open: false, rows: [] as Row[], search: '', chosen: [] as Row[] })
const [showLibrary, fetching] = action(async () => {
  const { rows } = await get('/tsl/library', { kind: kind.value })
  Object.assign(library, { rows, search: '', chosen: [], open: true })
})
const existing = computed(() => new Set([...m.value.properties, ...m.value.events, ...m.value.services].map((x) => x.id)))
const options = computed(() => library.rows.filter((x) => [x.item.id, x.item.name, x.source || t('自建')].join(' ').toLowerCase().includes(library.search.trim().toLowerCase())))
const [collect] = action(async (row: Row) => {
  await post('/tsl/library', { kind: kind.value, item: row })
  ok(t('已存入物模型库'))
})
const [removeEntry] = action(async (row: Row) => {
  if (!await sure(t('从库中移除“{0}”？已使用的产品不受影响。', row.item.name), t('移除'))) return
  await del('/tsl/library/' + row.savedId)
  library.rows = library.rows.filter((x) => x.key !== row.key)
  library.chosen = library.chosen.filter((x) => x.key !== row.key)
})
const [compose, composing] = action(async () => {
  const next = await post('/tsl/compose', { draft: m.value, keys: library.chosen.map((x) => x.key), kind: kind.value })
  m.value = tslOf(next.tsl)
  library.open = false
  ok(t('已加入草稿，保存后生效'))
})
const json = reactive({ show: false, v: null as any })
function apply() {
  if (!json.v || typeof json.v !== 'object') return bad(t('内容不是 JSON 对象'))
  m.value = tslOf(json.v)
  json.show = false
}
const flags = (x: Prop) => [x.write && t('可设置'), x.formula && t('计算得出'), x.history === false && t('不存历史'), x.chart && t('曲线'), x.monitor && t('重点')].filter(Boolean)
const range = (x: Prop) => (x.type === 'enum' ? Object.values(x.enum || {}).join(' / ') : x.type === 'bool' ? `${x.trueName || t('开')} / ${x.falseName || t('关')}` : x.min !== undefined || x.max !== undefined ? `${x.min ?? '–∞'} ~ ${x.max ?? '∞'}` : '')
</script>

<template>
  <section class="panel">
    <div class="row wrap pad" style="padding-bottom: 12px">
      <el-radio-group v-model="kind"><el-radio-button value="properties">{{ $t('属性') }} {{ m.properties.length }}</el-radio-button><el-radio-button value="services">{{ $t('功能') }} {{ m.services.length }}</el-radio-button><el-radio-button value="events">{{ $t('事件') }} {{ m.events.length }}</el-radio-button></el-radio-group>
      <span class="dim small">{{ kind === 'properties' ? $t('设备能上报或能设置的量') : kind === 'services' ? $t('让设备做一件事，例如重启、拍照') : $t('设备主动通知的事情，例如故障、门开') }}</span>
      <span class="grow" />
      <Tone v-if="dirty" v="warn" :text="$t('有改动没保存')" />
      <el-button v-if="!readonly" :loading="fetching" @click="showLibrary">{{ $t('物模型库') }}</el-button>
      <el-button :icon="Document" @click="((json.v = JSON.parse(JSON.stringify(m))), (json.show = true))">JSON</el-button>
      <template v-if="!readonly"><el-button :icon="Plus" @click="open(-1)">{{ $t('添加') }}</el-button><el-button v-if="dirty" @click="reset">{{ $t('放弃改动') }}</el-button><el-button type="primary" :disabled="!dirty" :loading="busy" @click="save">{{ $t('保存') }}</el-button></template>
    </div>
    <el-table :data="list" row-key="id">
      <el-table-column :label="$t('名称')" min-width="150"><template #default="{ row, $index }"><button class="link" @click="open($index)">{{ row.name }}</button><div v-if="row.nameEn" class="dim small">{{ row.nameEn }}</div></template></el-table-column>
      <el-table-column :label="$t('标识')" min-width="120"><template #default="{ row }"><code>{{ row.id }}</code></template></el-table-column>
      <template v-if="kind === 'properties'">
        <el-table-column :label="$t('数据类型')" width="110"><template #default="{ row }">{{ $t(propTypes[row.type]) }}</template></el-table-column>
        <el-table-column :label="$t('单位')" width="90" prop="unit" />
        <el-table-column :label="$t('取值')" min-width="170" show-overflow-tooltip><template #default="{ row }">{{ range(row) }}</template></el-table-column>
        <el-table-column label="" min-width="190"><template #default="{ row }"><el-tag v-for="f in flags(row)" :key="String(f)" size="small" type="info" style="margin-right: 5px">{{ f }}</el-tag></template></el-table-column>
      </template>
      <el-table-column v-if="kind === 'services'" :label="$t('输入参数')" min-width="200"><template #default="{ row }">{{ (row.input || []).map((x: Prop) => x.name).join('、') || $t('无') }}</template></el-table-column>
      <el-table-column v-if="kind === 'events'" :label="$t('级别')" width="110"><template #default="{ row }"><Tone of="event_level" :v="row.level" /></template></el-table-column>
      <el-table-column v-if="kind !== 'properties'" :label="$t('输出参数')" min-width="200"><template #default="{ row }">{{ (row.output || []).map((x: Prop) => x.name).join('、') || $t('无') }}</template></el-table-column>
      <el-table-column v-if="!readonly" width="202" align="right"><template #default="{ row, $index }"><button type="button" class="link" @click="collect(row)">{{ $t('存入库') }}</button><el-button :icon="Top" text size="small" :disabled="!$index" :title="$t('上移')" @click="move($index, -1)" /><el-button :icon="Bottom" text size="small" :disabled="$index === list.length - 1" :title="$t('下移')" style="margin: 0" @click="move($index, 1)" /><el-button :icon="Delete" text size="small" :title="$t('删除')" style="margin: 0" @click="remove($index)" /></template></el-table-column>
      <template #empty><div class="empty">{{ kind === 'properties' ? $t('还没有属性。加上设备会上报的量，比如温度、开关。') : $t('没有就不用填') }}</div></template>
    </el-table>
    <el-dialog v-model="library.open" :title="$t('物模型库')" width="min(830px, 96vw)" append-to-body destroy-on-close>
      <el-input v-model="library.search" clearable :placeholder="$t('按名称、标识或来源搜索')" />
      <el-table :data="options" row-key="key" max-height="420" @selection-change="(rows: Row[]) => library.chosen = rows">
        <el-table-column type="selection" width="44" :selectable="(r: Row) => !existing.has(r.item.id)" reserve-selection />
        <el-table-column :label="$t('名称')" min-width="140"><template #default="{ row }">{{ row.item.name }} <span v-if="row.item.unit" class="dim">{{ row.item.unit }}</span></template></el-table-column>
        <el-table-column :label="$t('标识')" min-width="140"><template #default="{ row }"><code>{{ row.item.id }}</code> <el-tag v-if="existing.has(row.item.id)" type="warning" size="small">{{ $t('标识冲突') }}</el-tag></template></el-table-column>
        <el-table-column :label="$t('来源')" min-width="150"><template #default="{ row }">{{ row.source || $t('自建') }}</template></el-table-column>
        <el-table-column width="80" align="right"><template #default="{ row }"><button type="button" v-if="row.canRemove" class="link" @click="removeEntry(row)">{{ $t('移除') }}</button></template></el-table-column>
      </el-table>
      <template #footer><el-button @click="library.open = false">{{ $t('取消') }}</el-button><el-button type="primary" :disabled="!library.chosen.length" :loading="composing" @click="compose">{{ $t('加入草稿') }} ({{ library.chosen.length }})</el-button></template>
    </el-dialog>
    <PropForm ref="form" :ids="m.properties.map((x) => x.id)" @done="done" />
    <el-dialog v-model="item.show" :title="kind === 'services' ? $t('功能') : $t('事件')" width="560" append-to-body>
      <el-form label-position="top">
        <div class="two"><el-form-item :label="$t('名称')" required><el-input v-model="item.m.name" /></el-form-item><el-form-item :label="$t('标识')" required><el-input v-model="item.m.id" class="mono" /></el-form-item></div>
        <el-form-item :label="$t('英文名称')"><el-input v-model.trim="item.m.nameEn" maxlength="128" :placeholder="$t('可选，留空使用原名称')" /></el-form-item>
        <el-form-item v-if="kind === 'events'" :label="$t('级别')"><el-radio-group v-model="item.m.level"><el-radio-button v-for="o in opts('event_level')" :key="o.value" :value="o.value">{{ o.label }}</el-radio-button></el-radio-group></el-form-item>
        <el-form-item v-if="kind === 'services'" :label="$t('输入参数')"><PropTable v-model="item.m.input" param input /></el-form-item>
        <el-form-item :label="kind === 'services' ? $t('设备回答的内容') : $t('事件带的内容')"><PropTable v-model="item.m.output" param /></el-form-item>
        <el-form-item v-if="kind === 'services'"><el-checkbox v-model="item.m.danger">{{ $t('有风险，执行前再确认一次') }}</el-checkbox><el-checkbox v-model="item.m.async">{{ $t('要执行很久，不等结果') }}</el-checkbox></el-form-item>
        <el-form-item :label="$t('说明')"><el-input v-model="item.m.desc" /></el-form-item>
      </el-form>
      <template #footer><el-button @click="item.show = false">{{ $t('取消') }}</el-button><el-button type="primary" @click="doneItem">{{ $t('确定') }}</el-button></template>
    </el-dialog>
    <el-dialog v-model="json.show" :title="$t('物模型 JSON')" width="720"><Code v-if="json.show" v-model="json.v" json height="460px" :readonly="readonly" /><template #footer><el-button @click="json.show = false">{{ $t('关闭') }}</el-button><el-button v-if="!readonly" type="primary" @click="apply">{{ $t('用这份内容替换') }}</el-button></template></el-dialog>
  </section>
</template>

<style scoped>.two { display: grid; grid-template-columns: 1fr 1fr; gap: 0 18px; }</style>
