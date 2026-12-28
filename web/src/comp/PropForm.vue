<script setup lang="ts">
// Definition of one property, or of one parameter of a service or event (then without storage, writing and formulas).
import { computed, reactive, ref, watch } from 'vue'
import { t } from '../lib/i18n'
import { propTypes, type Prop } from '../lib/tsl'
import { bad } from '../lib/ui'
import Kv from './Kv.vue'
import PropTable from './PropTable.vue'

const p = defineProps<{ param?: boolean; input?: boolean; ids?: string[] }>()
const emit = defineEmits<{ done: [p: Prop] }>()
const shown = ref(false), old = ref(''), m = reactive<any>({})
const units = ['℃', '%', '%RH', 'V', 'A', 'W', 'kW', 'kWh', 'Hz', 'Pa', 'kPa', 'MPa', 'bar', 'm', 'mm', 'm/s', 'km/h', 'm³', 'm³/h', 'L/min', 'kg', 't', 'lx', 'dB', 'dBm', 'ppm', 'mg/L', 'μg/m³', 'rpm', 's', 'min', 'h', '°']

function open(x?: Prop) {
  for (const k of Object.keys(m)) delete m[k]
  Object.assign(m, { id: '', name: '', type: 'float', history: true }, x ? JSON.parse(JSON.stringify(x)) : {})
  if (m.history === undefined) m.history = true
  if (m.type === 'array' && !m.item) m.item = { id: 'item', name: 'item', type: 'float' }
  old.value = x?.id || ''
  shown.value = true
}
watch(() => m.type, (v) => { if (v === 'array' && !m.item) m.item = { id: 'item', name: 'item', type: 'float' } })
const num = computed(() => m.type === 'int' || m.type === 'float')
function done() {
  if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(m.id)) return bad(t('标识要以字母或下划线开头，只能有字母、数字、下划线'))
  if (m.id !== old.value && p.ids?.includes(m.id)) return bad(t('标识“{0}”已经有了', m.id))
  if (!m.name) return bad(t('请填写{0}', t('名称')))
  if (m.type === 'enum' && !Object.keys(m.enum || {}).length) return bad(t('请至少填一个枚举值'))
  // Only what belongs to the type is kept, and only what differs from the default.
  const keep: Record<string, string[]> = { int: ['unit', 'min', 'max', 'step'], float: ['unit', 'min', 'max', 'step', 'digits'], bool: ['trueName', 'falseName'], enum: ['enum'], text: ['maxLen'], object: ['fields'], array: ['item'], time: [] }
  const out: any = { id: m.id, name: m.name, type: m.type }
  for (const k of [...keep[m.type], 'desc', 'nameEn', ...(p.param ? (p.input ? ['optional'] : []) : ['write', 'chart', 'monitor', 'formula', 'icon', 'sort'])]) if (m[k] !== undefined && m[k] !== null && m[k] !== '' && m[k] !== false) out[k] = m[k]
  if (!p.param && !m.history) out.history = false
  shown.value = false
  emit('done', out)
}
defineExpose({ open })
</script>

<template>
  <el-dialog v-model="shown" :title="old ? $t('修改 {0}', old) : param ? $t('加参数') : $t('加属性')" width="600" append-to-body>
    <el-form label-position="top" class="g" @submit.prevent="done">
      <el-form-item :label="$t('名称')" required><el-input v-model="m.name" :placeholder="$t('例如 温度')" /></el-form-item>
      <el-form-item :label="$t('标识')" required><el-input v-model="m.id" placeholder="temp" class="mono" /><div v-if="old && m.id !== old && !param" class="hint">{{ $t('改标识后，原来的历史数据就对不上了。') }}</div></el-form-item>
      <el-form-item :label="$t('英文名称')" class="wide"><el-input v-model.trim="m.nameEn" maxlength="128" :placeholder="$t('可选，留空使用原名称')" /></el-form-item>
      <el-form-item :label="$t('数据类型')"><el-select v-model="m.type"><el-option v-for="(l, k) in propTypes" :key="k" :value="k" :label="$t(l)" /></el-select></el-form-item>
      <el-form-item v-if="num" :label="$t('单位')"><el-select v-model="m.unit" filterable allow-create clearable default-first-option :placeholder="$t('可以自己填')"><el-option v-for="u in units" :key="u" :value="u" /></el-select></el-form-item>
      <template v-if="num">
        <el-form-item :label="$t('最小值')"><el-input-number v-model="m.min" controls-position="right" :placeholder="$t('不限')" /></el-form-item>
        <el-form-item :label="$t('最大值')"><el-input-number v-model="m.max" controls-position="right" :placeholder="$t('不限')" /></el-form-item>
        <el-form-item :label="$t('调节步长')"><el-input-number v-model="m.step" :min="0" controls-position="right" :placeholder="$t('自动')" /></el-form-item>
        <el-form-item v-if="m.type === 'float'" :label="$t('显示几位小数')"><el-input-number v-model="m.digits" :min="0" :max="8" controls-position="right" :placeholder="$t('自动')" /></el-form-item>
      </template>
      <template v-if="m.type === 'bool'">
        <el-form-item :label="$t('“真”显示为')"><el-input v-model="m.trueName" :placeholder="$t('开')" /></el-form-item><el-form-item :label="$t('“假”显示为')"><el-input v-model="m.falseName" :placeholder="$t('关')" /></el-form-item>
      </template>
      <el-form-item v-if="m.type === 'enum'" class="w" :label="$t('枚举值')" required><Kv v-model="m.enum" :names="[$t('设备上报的值，如 0'), $t('显示名称')]" /></el-form-item>
      <el-form-item v-if="m.type === 'text'" :label="$t('最大长度')"><el-input-number v-model="m.maxLen" :min="0" controls-position="right" :placeholder="$t('不限')" /></el-form-item>
      <el-form-item v-if="m.type === 'array' && m.item" :label="$t('元素类型')"><el-select v-model="m.item.type"><el-option v-for="(l, k) in propTypes" v-show="k !== 'array'" :key="k" :value="k" :label="$t(l)" /></el-select></el-form-item>
      <el-form-item v-if="m.type === 'object' || (m.type === 'array' && m.item?.type === 'object')" class="w" :label="$t('成员')"><PropTable v-if="m.type === 'object'" v-model="m.fields" param /><PropTable v-else v-model="m.item.fields" param /></el-form-item>
      <template v-if="!param">
        <el-form-item class="w flags">
          <el-checkbox v-model="m.write">{{ $t('可以设置') }}</el-checkbox><el-checkbox v-model="m.history">{{ $t('保存历史') }}</el-checkbox><el-checkbox v-model="m.chart">{{ $t('详情页画曲线') }}</el-checkbox><el-checkbox v-model="m.monitor">{{ $t('重点显示') }}</el-checkbox></el-form-item>
        <el-form-item class="w" :label="$t('计算公式')"><el-input v-model="m.formula" placeholder="voltage * current / 1000" class="mono" /><div class="hint">{{ $t('由其他属性算出来的才填。设备上报用到的属性时，平台自动算出这一项。') }}</div></el-form-item>
      </template>
      <el-form-item v-if="input" class="w"><el-checkbox v-model="m.optional">{{ $t('可以不填') }}</el-checkbox></el-form-item>
      <el-form-item class="w" :label="$t('说明')"><el-input v-model="m.desc" /></el-form-item>
    </el-form>
    <template #footer><el-button @click="shown = false">{{ $t('取消') }}</el-button><el-button type="primary" @click="done">{{ $t('确定') }}</el-button></template>
  </el-dialog>
</template>

<style scoped>.g { display: grid; grid-template-columns: 1fr 1fr; gap: 0 18px; } .w { grid-column: 1 / -1; }</style>
