<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import Chart from '../../comp/Chart.vue'
import EntityPage from '../../comp/EntityPage.vue'
import Tone from '../../comp/Tone.vue'
import { get, post, type Row } from '../../lib/api'
import { ago, dur, pretty, time } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { live } from '../../lib/live'
import { esc, tipRow } from '../../lib/palette'
import { can, opts } from '../../lib/store'
import { action, ok } from '../../lib/ui'

const page = ref<InstanceType<typeof EntityPage>>(), stats = ref<Row>(), cur = ref<{ row: Row; refs: any }>()
const load = async () => { try { stats.value = await get('/alert/stats', { from: new Date(new Date().setHours(0, 0, 0, 0) - 13 * 86400000).toISOString() }) } catch { /* the list says what is wrong */ } }
void load()
const [open] = action(async (r: Row) => (cur.value = await get('/e/alert/' + r.id)))
const wish = +(useRoute().query.id || 0)
if (wish) void open({ id: wish })
let soon = 0
live({ kinds: ['alert'], on: () => { clearTimeout(soon); soon = window.setTimeout(() => { void load(); void page.value?.reload() }, 800) } })
onBeforeUnmount(() => clearTimeout(soon))

const h = reactive({ show: false, ids: [] as number[], status: 'closed', result: '' })
const ask = (rows: Row[]) => { h.ids = rows.map((r) => r.id); h.result = ''; h.status = 'closed'; h.show = true }
const [handle, busy] = action(async () => { const r = await post('/alert/handle', { ids: h.ids, status: h.status, result: h.result }); h.show = false; ok(t('已处理 {0} 条', r?.count ?? h.ids.length)); cur.value = undefined; await Promise.all([page.value!.reload(), load()]) })
const undone = (r: Row) => ['open', 'doing', 'recovered'].includes(r.status)
const days = computed(() => (_: any, s: string[]) => { const l = (stats.value?.days || []) as Row[]; return { xAxis: { type: 'category', data: l.map((x) => x.day.slice(5)) }, yAxis: { type: 'value', minInterval: 1, splitNumber: 2 }, tooltip: { trigger: 'axis', formatter: (e: any) => `<div style="opacity:.7">${esc(e[0].axisValue)}</div>` + tipRow(s[0], String(e[0].value), t('告警')) }, series: [{ type: 'bar', data: l.map((x) => x.count), barMaxWidth: 18, itemStyle: { color: s[0], borderRadius: [4, 4, 0, 0] } }], grid: { left: 4, right: 6, top: 10, bottom: 2, containLabel: true } } })
</script>

<template>
  <EntityPage ref="page" entity="alert" sort="-id" :cols="['createdAt', 'level', 'name', 'deviceId', 'detail', 'count', 'status', 'handler']" :action-width="110" @open="open">
    <template #before><div v-if="stats" class="top"><div v-for="o in [...opts('alert_level')].reverse()" :key="o.value" class="panel lv"><Tone of="alert_level" :v="o.value" /><b>{{ stats.left?.find((x: Row) => x.k === o.value)?.n || 0 }}</b><small>{{ $t('未处理') }}</small></div><div class="panel pad ch"><small class="dim">{{ $t('近 14 天') }}</small><Chart :option="days" height="76px" /></div></div></template>
    <template #c-level="{ row }"><Tone of="alert_level" :v="row.level" /></template><template #c-status="{ row }"><Tone of="alert_status" :v="row.status" /></template><template #c-name="{ row }"><button class="link" @click="open(row)">{{ row.name }}</button></template>
    <template #c-deviceId="{ row, refs }"><router-link v-if="row.deviceId" :to="'/device/' + row.deviceId">{{ refs.device?.[row.deviceId] || '#' + row.deviceId }}</router-link></template>
    <template #batch="{ rows }"><el-button v-if="can('alert:handle')" type="primary" @click="ask(rows)">{{ $t('批量处理') }}</el-button></template>
    <template #actions="{ row }"><button v-if="undone(row) && can('alert:handle')" class="link" @click="ask([row])">{{ $t('处理') }}</button><button v-else class="link" @click="open(row)">{{ $t('详情') }}</button></template>
  </EntityPage>
  <el-drawer :model-value="!!cur" :title="cur?.row.name" size="min(520px, 100vw)" @update:model-value="cur = undefined"><template v-if="cur"><div class="kv">
      <span>{{ $t('级别') }}</span><Tone of="alert_level" :v="cur.row.level" /><span>{{ $t('状态') }}</span><Tone of="alert_status" :v="cur.row.status" /><span>{{ $t('设备') }}</span><router-link :to="'/device/' + cur.row.deviceId">{{ cur.refs.device?.[cur.row.deviceId] }}</router-link>
      <span>{{ $t('内容') }}</span><div>{{ cur.row.detail }}</div><span>{{ $t('发生时间') }}</span><div>{{ time(cur.row.createdAt) }}　<span class="dim">{{ ago(cur.row.createdAt) }}</span></div><template v-if="cur.row.count > 1"><span>{{ $t('次数') }}</span><div>{{ cur.row.count }}</div></template>
      <template v-if="cur.row.recoverAt"><span>{{ $t('恢复时间') }}</span><div>{{ time(cur.row.recoverAt) }}　<span class="dim">{{ $t('持续 {0}', dur((+new Date(cur.row.recoverAt) - +new Date(cur.row.createdAt)) / 1000)) }}</span></div></template><template v-if="cur.row.handler"><span>{{ $t('处理人') }}</span><div>{{ cur.row.handler }}　{{ time(cur.row.handledAt) }}</div><span>{{ $t('处理结果') }}</span><div>{{ cur.row.result || '–' }}</div></template></div>
      <h4>{{ $t('触发时的数据') }}</h4><pre class="res">{{ pretty(cur.row.data) }}</pre></template>
    <template #footer><el-button v-if="cur && undone(cur.row) && can('alert:handle')" type="primary" @click="ask([cur.row])">{{ $t('处理') }}</el-button></template></el-drawer>
  <el-dialog v-model="h.show" :title="$t('处理告警')" width="460"><el-form label-position="top"><el-form-item><el-radio-group v-model="h.status"><el-radio-button value="closed">{{ $t('处理完了') }}</el-radio-button><el-radio-button value="doing">{{ $t('正在处理') }}</el-radio-button><el-radio-button value="ignored">{{ $t('忽略') }}</el-radio-button></el-radio-group></el-form-item><el-form-item :label="$t('说明')"><el-input v-model="h.result" type="textarea" :rows="3" maxlength="480" /></el-form-item></el-form><template #footer><el-button @click="h.show = false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="busy" @click="handle">{{ $t('确定') }}</el-button></template></el-dialog>
</template>

<style scoped>
.top { display: grid; grid-template-columns: repeat(4, minmax(110px, 1fr)) 3fr; gap: 14px; margin-bottom: 14px; } .lv { padding: 14px 18px; display: grid; } .lv b { font: 600 28px/1.25 var(--num); } .lv small { color: var(--dim); } .ch { padding: 8px 14px; } @media (max-width: 1000px) { .top { grid-template-columns: repeat(2, 1fr); } .ch { grid-column: 1 / -1; } }
h4 { font-size: 13.5px; margin: 20px 0 6px; } .res { background: var(--panel-2); border-radius: 7px; padding: 10px 12px; }
</style>
