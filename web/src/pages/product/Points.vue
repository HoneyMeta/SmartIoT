<script setup lang="ts">
// Registers that the platform reads itself, with a test read against a real channel.
import { Connection } from '@element-plus/icons-vue'
import { computed, reactive, ref } from 'vue'
import EntityPage from '../../comp/EntityPage.vue'
import RefSelect from '../../comp/RefSelect.vue'
import { post, type Row } from '../../lib/api'
import { t } from '../../lib/i18n'
import { can } from '../../lib/store'
import { tslOf } from '../../lib/tsl'
import { action, bad } from '../../lib/ui'

const p = defineProps<{ product: Row; device?: Row }>()
const page = ref<InstanceType<typeof EntityPage>>()
const props = computed(() => tslOf(p.product.tsl).properties)
const test = reactive({ show: false, channel: (p.device?.channelId || undefined) as number | undefined, unit: p.device?.subAddr || '1', results: {} as Record<number, { v?: any; e?: string }> })
const busy = ref(0)
async function read(r: Row) {
  if (!test.channel) return void (test.show = true)
  busy.value = r.id
  try {
    test.results[r.id] = { v: (await post('/channel/test', { channel: test.channel, unit: test.unit, point: r })).value }
  } catch (e: any) { test.results[r.id] = { e: e.message } } finally { busy.value = 0 }
}
const [all, running] = action(async () => {
  if (!test.channel) return bad(t('请选择通道'))
  test.show = false
  for (const r of page.value!.rows as Row[]) await read(r)
})
</script>

<template>
  <EntityPage ref="page" bare entity="poll_point" :fixed="device ? { deviceId: device.id } : { productId: product.id, deviceId: 0 }" :hide="['productId', 'deviceId']" :form-hide="['productId', 'deviceId']" sort="id" :action-width="190">
    <template #before><p class="hint" style="margin: 0 0 10px">{{ $t('平台按这张表主动采集。设备上要选好采集通道，Modbus 设备还要在“子设备地址”里填从站号。') }}</p></template>
    <template #tools><el-button v-if="can('channel:read')" :icon="Connection" :loading="running" @click="test.show = true">{{ $t('试读') }}</el-button></template>
    <template #c-ident="{ row }"><button class="link" @click="page!.edit(row)">{{ props.find((x) => x.id === row.ident)?.name || row.ident }}</button> <code class="dim">{{ row.ident }}</code></template>
    <template #actions="{ row }"><span v-if="test.results[row.id]" class="cut" :title="test.results[row.id].e" :style="{ color: test.results[row.id].e ? 'var(--bad)' : 'var(--on)', maxWidth: '90px' }">{{ test.results[row.id].e ? $t('失败') : test.results[row.id].v }}</span><button v-else class="link" :disabled="busy === row.id" @click="read(row)">{{ $t('试读') }}</button></template>
    <template #f-ident="{ model, field }"><el-form-item :label="field.label" required><el-select v-model="model.ident" filterable><el-option v-for="x in props" :key="x.id" :value="x.id" :label="x.name + '  ' + x.id" /></el-select><div v-if="!props.length" class="hint">{{ $t('先在物模型里加属性') }}</div></el-form-item></template>
  </EntityPage>
  <el-dialog v-model="test.show" :title="$t('用哪个通道试读')" width="420"><el-form label-position="top"><el-form-item :label="$t('采集通道')" required><RefSelect v-model="test.channel" entity="channel" /></el-form-item><el-form-item :label="$t('从站号或单元号')"><el-input v-model="test.unit" /></el-form-item></el-form>
    <template #footer><el-button type="primary" @click="all">{{ $t('全部读一遍') }}</el-button></template></el-dialog>
</template>
