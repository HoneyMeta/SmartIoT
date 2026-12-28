<script setup lang="ts">
// Everything about one device. Tabs that make no sense for it, or that the user may not open, are left out.
import { ArrowDown, Bell, Edit } from '@element-plus/icons-vue'
import { computed, defineAsyncComponent, onBeforeUnmount, provide, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import EntityForm from '../../comp/EntityForm.vue'
import EntityPage from '../../comp/EntityPage.vue'
import DeviceConf from '../../comp/DeviceConf.vue'
import Tone from '../../comp/Tone.vue'
import { get, post, type Row } from '../../lib/api'
import { ago, time } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { live } from '../../lib/live'
import { can, S } from '../../lib/store'
import { tslOf } from '../../lib/tsl'
import { action, copy, ok, show, sure } from '../../lib/ui'
import Info from './Info.vue'
import Values from './Values.vue'

const HistoryTab = defineAsyncComponent(() => import('./HistoryTab.vue')), Raw = defineAsyncComponent(() => import('./Raw.vue'))
const Points = defineAsyncComponent(() => import('../product/Points.vue'))

const p = defineProps<{ id: string }>()
const route = useRoute(), router = useRouter()
const id = computed(() => Number(p.id))
const d = ref<Row>(), alarms = ref(0), tick = ref(0)
const tsl = computed(() => tslOf(d.value?.product.tsl))
const tab = ref((route.query.tab as string) || 'live')
watch(tab, (v) => router.replace({ query: { ...route.query, tab: v } }))

async function load() {
  try {
    const r = await get('/device/' + id.value)
    d.value = r
    S.title = r.device.name
    alarms.value = can('alert:read') ? (await get('/e/alert', { 'f.deviceId': id.value, 'f.status.in': 'open,doing', size: 1 })).total : 0
  } catch (e) {
    show(e)
  }
}
watch(id, load, { immediate: true })
onBeforeUnmount(() => (S.title = ''))

const cmds = ref<Row[]>([])
provide('cmds', cmds)
live({
  devices: computed(() => [id.value]),
  back: load,
  on: (m) => {
    if (m.device !== id.value || !d.value) return
    if (m.kind === 'props') {
      const now = m.data.at || m.at
      for (const [k, v] of Object.entries(m.data.props)) d.value.reported[k] = { v, t: now }
      d.value.device.lastSeen = new Date(now).toISOString()
    } else if (m.kind === 'state') d.value.state = m.data.state
    else if (m.kind === 'alert') void load()
    else if (m.kind === 'command') {
      const i = cmds.value.findIndex((x) => x.id === m.data.id)
      if (i >= 0) cmds.value[i] = m.data
      else cmds.value.unshift(m.data)
      cmds.value.length = Math.min(cmds.value.length, 8)
    }
    tick.value++
  },
})

const form = ref<InstanceType<typeof EntityForm>>()
const secret = ref<Row>()
const [showSecret] = action(async () => (secret.value = await get(`/device/${id.value}/secret`)))
const [newSecret] = action(async () => {
  if (!(await sure(t('重置后，设备要换上新密钥才能再连上来。确定重置吗？'), t('重置')))) return
  secret.value!.secret = (await post(`/device/${id.value}/secret`)).secret
  ok(t('已重置'))
})
const own = computed(() => d.value?.own)
const pollable = computed(() => d.value?.device.channelId || d.value?.product.transport === 'modbus' || ['modbus', 'points'].includes(d.value?.product.codec))
</script>

<template>
  <div v-if="d" class="page">
    <section class="top panel">
      <img v-if="d.device.image || d.product.image" :src="d.device.image || d.product.image" alt="" />
      <svg v-else viewBox="0 0 60 66" class="cell" :class="d.state"><path d="M30 2 57 17.500v31L30 64 3 48.500v-31z" /><text x="30" y="40">{{ d.device.name.slice(0, 1) }}</text></svg>
      <div class="grow">
        <div class="row wrap"><h2>{{ d.device.name }}</h2><Tone of="device_state" :v="d.state" />
          <button v-if="alarms" class="alarm" @click="tab = 'alerts'"><el-icon><Bell /></el-icon>{{ $t('{0} 条告警未处理', alarms) }}</button></div>
        <div class="facts">
          <span>{{ $t('编号') }} <button class="link mono" :title="$t('复制')" @click="copy(d.device.code)">{{ d.device.code }}</button></span>
          <span>{{ $t('产品') }} <router-link v-if="can('product:read')" :to="'/product/' + d.product.id">{{ d.product.name }}</router-link><b v-else>{{ d.product.name }}</b></span>
          <span v-if="d.device.gatewayId">{{ $t('网关') }} <router-link :to="'/device/' + d.device.gatewayId">{{ d.refs.device }}</router-link><template v-if="d.device.subAddr"> / {{ d.device.subAddr }}</template></span>
          <span v-if="d.device.lastSeen" :title="time(d.device.lastSeen)">{{ $t('最近上报') }} <b>{{ ago(d.device.lastSeen) }}</b></span>
          <span v-if="d.device.firmware">{{ $t('固件') }} <b>{{ d.device.firmware }}</b></span>
          <span v-if="d.device.rssi">{{ $t('信号') }} <b>{{ d.device.rssi }} dBm</b></span>
        </div>
      </div>
      <div class="row wrap">
        <el-button v-if="own && can('device:update')" :icon="Edit" @click="form!.open({ id })">{{ $t('修改') }}</el-button>
        <el-dropdown v-if="own && can('device:debug')" trigger="click"><el-button>{{ $t('更多') }}<el-icon class="el-icon--right"><ArrowDown /></el-icon></el-button>
          <template #dropdown><el-dropdown-menu><el-dropdown-item @click="showSecret">{{ $t('连接信息和密钥') }}</el-dropdown-item></el-dropdown-menu></template></el-dropdown>
      </div>
    </section>

    <el-tabs v-model="tab" class="tabs">
      <el-tab-pane :label="$t('实时数据')" name="live"><Values :d="d" :tsl="tsl" @history="(k) => ((tab = 'history'), router.replace({ query: { tab: 'history', prop: k } }))" /></el-tab-pane>
      <el-tab-pane v-if="tsl.properties.length" :label="$t('历史数据')" name="history" lazy><HistoryTab :id="id" :tsl="tsl" :first="route.query.prop as string" /></el-tab-pane>
      <el-tab-pane v-if="can('device_event:read')" :label="$t('事件')" name="events" lazy><EntityPage bare entity="device_event" :fixed="{ deviceId: id }" /></el-tab-pane>
      <el-tab-pane v-if="can('command:read')" :label="$t('指令')" name="commands" lazy><EntityPage bare entity="command" :fixed="{ deviceId: id }" :cols="['ident', 'kind', 'params', 'status', 'source', 'username', 'error', 'createdAt', 'doneAt']" /></el-tab-pane>
      <el-tab-pane v-if="can('alert:read')" name="alerts" lazy><template #label>{{ $t('告警') }}<sup v-if="alarms" class="n">{{ alarms }}</sup></template><EntityPage bare entity="alert" :fixed="{ deviceId: id }" /></el-tab-pane>
      <el-tab-pane v-if="d.product.nodeType === 'gateway' && can('device:read')" :label="$t('子设备') + (d.subs ? ' ' + d.subs : '')" name="subs" lazy>
        <EntityPage bare entity="device" :fixed="{ gatewayId: id }" :cols="['name', 'subAddr', 'code', 'productId', 'state', 'lastSeen']" :form-hide="['config', 'channelId']" @open="(r) => router.push('/device/' + r.id)" @saved="load"><template #c-state="{ row }"><Tone of="device_state" :v="row.state" /></template></EntityPage></el-tab-pane>
      <el-tab-pane v-if="own && pollable && can('poll_point:read')" :label="$t('点表')" name="points" lazy>
        <p class="hint" style="margin: 0 0 4px">{{ $t('这里的点只对这台设备生效，和产品点表里标识相同的，以这里为准。') }}</p>
        <Points :product="d.product" :device="d.device" /></el-tab-pane>
      <el-tab-pane v-if="own && can('device:debug')" :label="$t('报文与调试')" name="raw" lazy><Raw :id="id" :tsl="tsl" :until="d.traceUntil" @changed="load" /></el-tab-pane>
      <el-tab-pane :label="$t('资料')" name="info" lazy><Info :d="d" /></el-tab-pane>
    </el-tabs>

    <EntityForm ref="form" entity="device" :hide="['config']" @saved="load"><template #bottom="{ model }"><DeviceConf :model="model" /></template></EntityForm>
    <el-dialog :model-value="!!secret" :title="$t('连接信息')" width="560" @close="secret = undefined">
      <div v-if="secret" class="kv"><template v-for="[l, v] in [[$t('用户名'), secret.username], [$t('客户端标识'), secret.code], [$t('产品标识'), secret.productKey], [$t('设备编号'), secret.code], [$t('设备密钥'), secret.secret]]" :key="l"><span>{{ l }}</span><button class="link mono" :title="$t('复制')" @click="copy(v)">{{ v }}</button></template></div>
      <p class="hint" style="margin-top: 14px">{{ $t('MQTT 的密码可以直接用设备密钥，也可以按协议文档计算签名。') }}</p>
      <template #footer><el-button type="danger" plain @click="newSecret">{{ $t('重置密钥') }}</el-button><el-button @click="secret = undefined">{{ $t('关闭') }}</el-button></template>
    </el-dialog>
  </div>
  <div v-else v-loading="true" class="page" style="height: 300px" />
</template>

<style scoped>
.top { display: flex; flex-wrap: wrap; align-items: center; gap: 18px; padding: 16px 20px; }
.top img, .cell { width: 60px; height: 66px; object-fit: contain; flex: none; }
.cell path { fill: var(--never); } .cell.online path { fill: var(--on); } .cell.offline path { fill: var(--off); } .cell text { fill: #fff; font: 600 24px var(--num); text-anchor: middle; }
h2 { font-size: 20px; line-height: 1.3; }
.facts { display: flex; flex-wrap: wrap; gap: 4px 22px; margin-top: 6px; color: var(--dim); font-size: 13.5px; } .facts b { font-weight: 500; color: var(--text); }
.alarm { display: inline-flex; align-items: center; gap: 5px; border: 0; border-radius: 12px; padding: 2px 10px; background: color-mix(in srgb, var(--bad) 13%, transparent); color: var(--bad); font: inherit; font-size: 13px; cursor: pointer; }
.tabs { margin-top: 10px; } .n { margin-left: 4px; color: var(--bad); font-weight: 600; }
</style>
