<script setup lang="ts">
import { onBeforeUnmount, reactive, ref, watch } from 'vue'
import ConfigForm from '../../comp/ConfigForm.vue'
import EntityPage from '../../comp/EntityPage.vue'
import RefSelect from '../../comp/RefSelect.vue'
import Tone from '../../comp/Tone.vue'
import { get, type Row } from '../../lib/api'
import { ago, time } from '../../lib/fmt'
import { channelForms } from '../../lib/forms'
import { t } from '../../lib/i18n'
import { opts } from '../../lib/store'
import { action } from '../../lib/ui'

const page = ref<InstanceType<typeof EntityPage>>()
const check = (m: Row) => {
  const f = channelForms[m.kind]
  if (f && !m.addr) return t('请填写{0}', t('地址'))
  if (m.kind?.endsWith('_server') || m.kind === 'modbus_dtu') { if (!/:\d+$/.test(m.addr)) return t('监听地址要写成 :端口，例如 {0}', f.addr) }
}
const lost = reactive({ show: false, name: '', rows: [] as Row[], id: 0 })
const [look] = action(async (r: Row) => { lost.rows = await get('/access/strangers', { channel: r.id }); lost.name = r.name; lost.id = r.id; lost.show = true })
const spaced = (x: Row) => (x.hex ? x.packet.replace(/(..)(?=.)/g, '$1 ') : x.packet)
const model = ref<Row>()
watch(() => model.value?.kind, (k, o) => { if (o && k !== o && model.value) model.value.config = {} })
const timer = setInterval(() => !document.hidden && !lost.show && void page.value?.reload(), 20000)
onBeforeUnmount(() => clearInterval(timer))

</script>

<template>
  <EntityPage ref="page" entity="channel" :check="check" :cols="['name', 'kind', 'addr', 'productId', 'state', 'conns', 'enabled']" :action-width="200" @form-opened="(m) => (model = m)">
    <template #before><p class="lead">{{ $t('不走 MQTT、HTTP 的设备从这里接入：平台监听一个端口等设备连上来，或者主动去连设备。') }}</p></template>
    <template #c-state="{ row }"><el-tooltip v-if="row.error" :content="row.error"><Tone of="run_state" :v="row.state" /></el-tooltip><Tone v-else of="run_state" :v="row.state" /></template>
    <template #actions="{ row }"><button v-if="/server|dtu/.test(row.kind)" class="link" @click="look(row)">{{ $t('没认出的') }}</button></template>
    <template #f-kind="{ model: m, field, id }"><el-form-item :label="field.label" required class="wide"><el-select v-model="m.kind" filterable :disabled="!!id"><el-option v-for="o in opts('channel_kind')" :key="o.value" :value="o.value" :label="o.label" /></el-select></el-form-item></template>
    <template #f-addr="{ model: m, field }"><el-form-item v-if="m.kind" :label="field.label" required class="wide"><el-input v-model="m.addr" :placeholder="channelForms[m.kind]?.addr" class="mono" /><div class="hint">{{ $t(channelForms[m.kind]?.hint || '') }}</div></el-form-item></template>
    <template #f-productId="{ model: m, field }"><el-form-item v-if="m.kind && !['modbus_tcp', 'modbus_rtu'].includes(m.kind)" :label="field.label" class="wide"><RefSelect v-model="m.productId" entity="product" /><div class="hint">{{ $t('允许自动建档的产品，新设备第一次连上来时归到它下面。') }}</div></el-form-item></template>
    <template #f-config="{ model: m }"><template v-if="m.kind"><el-divider class="wide" content-position="left">{{ $t('通道参数') }}</el-divider><ConfigForm v-model="m.config" :items="channelForms[m.kind]?.items || []" /></template></template>
  </EntityPage>
  <el-dialog v-model="lost.show" :title="$t('{0}：没认出的连接', lost.name)" width="760">
    <p class="dim" style="margin-bottom: 12px">{{ $t('连上来但没认出是哪台设备。对照收到的内容，检查注册包规则、设备编号和产品的认证方式。') }}</p>
    <el-table :data="lost.rows" max-height="420"><el-table-column :label="$t('时间')" width="110"><template #default="{ row }"><span :title="time(row.at)">{{ ago(row.at) }}</span></template></el-table-column><el-table-column :label="$t('来源')" prop="remote" width="130" /><el-table-column :label="$t('收到的第一包')" min-width="200"><template #default="{ row }"><code style="word-break: break-all">{{ spaced(row) }}</code></template></el-table-column><el-table-column :label="$t('原因')" prop="error" min-width="200" /><el-table-column :label="$t('次数')" prop="n" width="70" /></el-table>
    <template #footer><el-button @click="look({ id: lost.id, name: lost.name })">{{ $t('刷新') }}</el-button></template>
  </el-dialog>
</template>
