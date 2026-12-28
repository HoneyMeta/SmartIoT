<script setup lang="ts">
// A list of conditions, joined by "all" or "any".
import { Delete, Plus } from '@element-plus/icons-vue'
import { computed } from 'vue'
import { t } from '../lib/i18n'
import { modelOf, opNames, opsFor, weekdays, type Cond, type Group } from '../lib/rules'
import type { Prop } from '../lib/tsl'
import { blank } from '../lib/tsl'
import RefSelect from './RefSelect.vue'
import ValueInput from './ValueInput.vue'

const p = defineProps<{ product?: number; first?: number; types?: string[]; others?: boolean; event?: string }>()
const model = defineModel<Group | null>()
const g = computed<Group>(() => ({ match: model.value?.match || 'all', items: model.value?.items || [] }))
const names: Record<string, string> = { prop: '属性', event: '事件参数', state: '在线状态', time: '时间段', var: '变量', expr: '表达式' }
const types = computed(() => p.types || ['prop', 'state', 'time', 'expr'])
const put = (items: Cond[], match = g.value.match) => (model.value = { match, items })
const set = (i: number, x: Partial<Cond>) => put(g.value.items.map((c, n) => (n === i ? { ...c, ...x } : c)))
const m = (c: Cond) => modelOf(c.device, p.product, p.first)
const list = (c: Cond): Prop[] => (c.type === 'event' ? m(c).events.find((e) => e.id === p.event)?.output || [] : m(c).properties)
const prop = (c: Cond) => list(c).find((x) => x.id === c.prop)
function pick(i: number, id: string) {
  const c = g.value.items[i], q = list(c).find((x) => x.id === id), ops = opsFor(q)
  set(i, { prop: id, op: ops.includes(c.op || '') ? c.op : ops[0], value: q && q.type !== 'text' ? blank(q) : '', value2: undefined })
}
const setType = (i: number, type: string) => put(g.value.items.map((c, n) => (n === i ? (type === 'state' ? { type, device: c.device || 0, state: 'online' } : type === 'time' ? { type, from: '08:00', to: '18:00', days: [] } : type === 'expr' ? { type, expr: '' } : { type, device: 0, op: '>' }) : c)))
const add = () => put([...g.value.items, { type: types.value[0], op: '>' }])
const many = (c: Cond) => (Array.isArray(c.value) ? c.value.map(String) : c.value !== undefined && c.value !== '' ? [String(c.value)] : [])
</script>

<template>
  <div class="conds">
    <div v-if="g.items.length > 1" class="row small"><el-radio-group :model-value="g.match" size="small" @change="(v: any) => put(g.items, v)"><el-radio-button value="all">{{ $t('全部满足') }}</el-radio-button><el-radio-button value="any">{{ $t('满足一个') }}</el-radio-button></el-radio-group></div>
    <div v-for="(c, i) in g.items" :key="i" class="c">
      <div class="f">
        <el-select v-if="types.length > 1" :model-value="c.type || 'prop'" class="t" @change="(v: string) => setType(i, v)"><el-option v-for="x in types" :key="x" :value="x" :label="$t(names[x])" /></el-select>
        <template v-if="c.type === 'time'">
          <el-time-select :model-value="c.from" start="00:00" step="00:30" end="23:30" class="s" :clearable="false" @change="(v: any) => set(i, { from: v })" /><span class="dim">–</span><el-time-select :model-value="c.to" start="00:00" step="00:30" end="24:00" class="s" :clearable="false" @change="(v: any) => set(i, { to: v })" />
          <el-checkbox-group :model-value="c.days?.length ? c.days : [1, 2, 3, 4, 5, 6, 7]" size="small" @change="(v: any) => set(i, { days: v.length === 7 ? [] : [...v].sort() })"><el-checkbox-button v-for="(d, n) in weekdays" :key="n" :value="n + 1">{{ $t(d) }}</el-checkbox-button></el-checkbox-group>
        </template>
        <el-input v-else-if="c.type === 'expr'" :model-value="c.expr" class="mono grow" placeholder="temp > 30 && hum < 40" @update:model-value="(v: string) => set(i, { expr: v })" />
        <template v-else>
          <RefSelect v-if="others !== false && c.type !== 'event' && c.type !== 'var'" :model-value="c.device || 0" entity="device" class="d" :placeholder="$t('触发设备')" @update:model-value="(v: any) => set(i, { device: v || 0, ...(c.type === 'state' ? {} : { prop: '', value: undefined }) })" />
          <el-select v-if="c.type === 'state'" :model-value="c.state" class="s" @change="(v: string) => set(i, { state: v })"><el-option value="online" :label="$t('在线')" /><el-option value="offline" :label="$t('离线')" /></el-select>
          <template v-else>
            <el-input v-if="c.type === 'var'" :model-value="c.prop" class="p" :placeholder="$t('变量名')" @update:model-value="(v: string) => set(i, { prop: v })" />
            <el-select v-else :model-value="c.prop" class="p" filterable allow-create :placeholder="$t('选属性')" @change="(v: string) => pick(i, v)"><el-option v-for="x in list(c)" :key="x.id" :value="x.id" :label="x.name" /></el-select>
            <el-select :model-value="c.op" class="s" @change="(v: string) => set(i, { op: v })"><el-option v-for="o in opsFor(prop(c))" :key="o" :value="o" :label="$t(opNames[o])" /></el-select>
            <template v-if="c.op !== 'changed'">
              <template v-if="c.op === 'in'"><el-select v-if="prop(c)?.type === 'enum'" :model-value="many(c)" multiple class="v" @change="(v: string[]) => set(i, { value: v.map((x) => (/^-?\d+$/.test(x) ? +x : x)) })"><el-option v-for="(l, k) in prop(c)!.enum" :key="k" :value="k" :label="l" /></el-select><el-input-tag v-else :model-value="many(c)" class="v" @update:model-value="(v: any) => set(i, { value: v })" /></template>
              <template v-else-if="prop(c)?.type === 'int' || prop(c)?.type === 'float'"><el-input-number :model-value="c.value" :controls="false" class="n" @update:model-value="(v: any) => set(i, { value: v })" /><template v-if="c.op === 'between' || c.op === 'outside'"><span class="dim">–</span><el-input-number :model-value="c.value2" :controls="false" class="n" @update:model-value="(v: any) => set(i, { value2: v })" /></template><span class="dim">{{ prop(c)?.unit }}</span></template>
              <ValueInput v-else-if="prop(c)" :model-value="c.value" :prop="prop(c)!" class="v" @update:model-value="(v: any) => set(i, { value: v })" />
              <template v-else><el-input :model-value="c.value" class="v" :placeholder="$t('值')" @update:model-value="(v: string) => set(i, { value: v !== '' && !isNaN(+v) ? +v : v })" /><el-input v-if="c.op === 'between' || c.op === 'outside'" :model-value="c.value2" class="v" @update:model-value="(v: string) => set(i, { value2: v !== '' && !isNaN(+v) ? +v : v })" /></template>
            </template>
          </template>
        </template>
      </div>
      <el-button :icon="Delete" text :title="$t('删除')" @click="put(g.items.filter((_, n) => n !== i))" />
    </div>
    <el-button :icon="Plus" size="small" @click="add">{{ t('加条件') }}</el-button>
  </div>
</template>

<style scoped>
.conds { display: grid; gap: 9px; justify-items: start; width: 100%; } .c { display: flex; gap: 6px; width: 100%; align-items: flex-start; } .f { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.t { width: 108px !important; flex: none; } .s { width: 112px !important; flex: none; } .d { width: 168px !important; flex: none; } .p { width: 150px !important; flex: none; } .n { width: 92px !important; flex: none; } .v { width: 170px; flex: none; }
</style>
