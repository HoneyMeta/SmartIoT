<script setup lang="ts">
// What a scheduled job sends: devices of one product, and one property or one service.
import { computed } from 'vue'
import { type Row } from '../lib/api'
import { deviceModel } from '../lib/rules'
import { blank, type Prop } from '../lib/tsl'
import RefSelect from './RefSelect.vue'
import ValueInput from './ValueInput.vue'

const model = defineModel<Row | null>()
const v = computed<Row>(() => model.value || {})
const set = (x: Row) => (model.value = { devices: [], kind: 'property', ident: '', params: {}, ...v.value, ...x })
const m = computed(() => deviceModel(v.value.devices?.[0]))
const props = computed(() => m.value.properties.filter((p) => p.write))
const pick = computed(() => (v.value.kind === 'service' ? 's:' + v.value.ident : Object.keys(v.value.params || {}).map((k) => 'p:' + k)[0] || ''))
function choose(s: string) {
  if (s.startsWith('s:')) { const x = m.value.services.find((y) => y.id === s.slice(2)); return set({ kind: 'service', ident: s.slice(2), params: Object.fromEntries((x?.input || []).map((p) => [p.id, blank(p)])) }) }
  const p = props.value.find((x) => x.id === s.slice(2))!
  set({ kind: 'property', ident: '', params: { [p.id]: blank(p) } })
}
const inputs = computed<Prop[]>(() => (v.value.kind === 'service' ? m.value.services.find((s) => s.id === v.value.ident)?.input || [] : props.value.filter((p) => p.id in (v.value.params || {}))))
defineExpose({ missing: () => (!v.value.devices?.length ? '设备' : !pick.value || pick.value === 's:' ? '要做什么' : undefined) })
</script>

<template>
  <div class="wide"><el-form-item :label="$t('设备')" required><RefSelect :model-value="v.devices" entity="device" multiple @update:model-value="(x: any) => set({ devices: x || [] })" /><div class="hint">{{ $t('选同一种产品的设备。设备离线时，上线后再下发。') }}</div></el-form-item>
    <template v-if="v.devices?.length"><el-form-item :label="$t('要做什么')" required><el-select :model-value="pick" @update:model-value="choose"><el-option-group v-if="props.length" :label="$t('设置属性')"><el-option v-for="p in props" :key="p.id" :value="'p:' + p.id" :label="p.name" /></el-option-group><el-option-group v-if="m.services.length" :label="$t('调用功能')"><el-option v-for="s in m.services" :key="s.id" :value="'s:' + s.id" :label="s.name" /></el-option-group></el-select></el-form-item>
      <el-form-item v-for="p in inputs" :key="p.id" :label="p.name"><ValueInput :model-value="v.params[p.id]" :prop="p" @update:model-value="(x: any) => set({ params: { ...v.params, [p.id]: x } })" /></el-form-item></template></div>
</template>

<style scoped>.wide { grid-column: 1 / -1; }</style>
