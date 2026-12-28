<script setup lang="ts">
// Sends a property value or calls a service, for one device or many of the same product, and shows how it went.
import { computed, reactive, ref } from 'vue'
import { post, type Row } from '../lib/api'
import { t } from '../lib/i18n'
import { label } from '../lib/store'
import { blank, withUnit, type Prop, type Service } from '../lib/tsl'
import { action, bad, ok, sure } from '../lib/ui'
import ValueInput from './ValueInput.vue'

const p = defineProps<{ devices: number[]; offline?: boolean }>()
const emit = defineEmits<{ done: [cmd: Row] }>()
const shown = ref(false), what = ref<{ prop?: Prop; service?: Service }>({}), model = reactive<Row>({}), use = reactive<Row>({}), queue = ref(false), result = ref<Row>()
const inputs = computed<Prop[]>(() => (what.value.prop ? [what.value.prop] : what.value.service?.input || []))
const many = computed(() => p.devices.length > 1)

function open(w: { prop?: Prop; service?: Service }, value?: any) {
  what.value = w
  result.value = undefined
  queue.value = !!p.offline
  for (const k of Object.keys(model)) delete model[k]
  for (const x of w.prop ? [w.prop] : w.service?.input || []) {
    model[x.id] = w.prop && value !== undefined && value !== null ? structuredClone(value) : blank(x)
    use[x.id] = !x.optional
  }
  shown.value = true
}
const [send, busy] = action(async () => {
  const { prop, service } = what.value
  if (service?.danger && !(await sure(t('“{0}”是有风险的操作，确定执行吗？', service.name), t('执行')))) return
  const params = Object.fromEntries(inputs.value.filter((x) => use[x.id] !== false).map((x) => [x.id, model[x.id]]))
  const body = { kind: prop ? 'property' : 'service', ident: service?.id || '', params, queue: queue.value }
  if (many.value) {
    const r = await post('/device/command', { ...body, ids: p.devices })
    if (r.failed.length) bad(t('已下发 {0} 台，{1} 台没有成功：{2}', r.sent, r.failed.length, r.failed.slice(0, 3).map((x: Row) => (x.name || x.id) + ' ' + x.error).join('；')))
    else ok(t('已下发 {0} 台', r.sent))
    shown.value = false
    emit('done', {})
    return
  }
  const c = await post(`/device/${p.devices[0]}/command`, { ...body, wait: !queue.value && !service?.async })
  result.value = c
  emit('done', c)
  if (['ok', 'pending', 'sent'].includes(c.status)) {
    ok(c.status === 'pending' ? t('设备上线后会自动下发') : c.status === 'sent' ? t('已下发') : t('设备已执行'))
    if (!c.result || !Object.keys(c.result).length) shown.value = false
  }
})
const outputs = computed(() => (result.value?.result ? Object.entries(result.value.result).map(([k, v]) => ({ k, p: what.value.service?.output?.find((x) => x.id === k), v })) : []))
defineExpose({ open })
</script>

<template>
  <el-dialog v-model="shown" :title="what.prop ? $t('设置{0}', what.prop.name) : what.service?.name" width="480" append-to-body>
    <p v-if="what.service?.desc || what.prop?.desc" class="dim" style="margin-bottom: 14px">{{ what.service?.desc || what.prop?.desc }}</p>
    <el-form label-position="top" @submit.prevent="send">
      <el-form-item v-for="x in inputs" :key="x.id">
        <template #label>{{ x.name }}<el-checkbox v-if="x.optional" v-model="use[x.id]" size="small" style="margin-left: 12px; height: 18px">{{ $t('填写') }}</el-checkbox></template>
        <ValueInput v-if="use[x.id] !== false" v-model="model[x.id]" :prop="x" />
      </el-form-item>
      <p v-if="!inputs.length" class="dim">{{ $t('这个功能没有参数，直接执行即可。') }}</p>
      <el-checkbox v-model="queue">{{ $t('设备不在线时先存着，上线后自动下发') }}</el-checkbox>
    </el-form>
    <el-alert v-if="result && ['failed', 'timeout'].includes(result.status)" type="error" :closable="false" show-icon :title="label('cmd_status', result.status)" :description="result.error" />
    <div v-if="outputs.length" class="kv panel pad" style="margin-top: 12px"><template v-for="o in outputs" :key="o.k"><span>{{ o.p?.name || o.k }}</span><b>{{ withUnit(o.p, o.v) }}</b></template></div>
    <template #footer><el-button @click="shown = false">{{ $t('关闭') }}</el-button><el-button type="primary" :loading="busy" @click="send">{{ many ? $t('下发给 {0} 台设备', devices.length) : what.service ? $t('执行') : $t('下发') }}</el-button></template>
  </el-dialog>
</template>
