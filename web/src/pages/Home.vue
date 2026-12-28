<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useRouter } from 'vue-router'
import Chart from '../comp/Chart.vue'
import Hive, { type Cell } from '../comp/Hive.vue'
import Tone from '../comp/Tone.vue'
import { get, type Row } from '../lib/api'
import { ago, num } from '../lib/fmt'
import { many, t } from '../lib/i18n'
import { live } from '../lib/live'
import { esc, tipRow } from '../lib/palette'
import { can, label, S } from '../lib/store'

const router = useRouter()
const d = ref<Row>(), board = ref<Row>({ rows: [], total: 0 }), alerts = ref<Row>({ rows: [], refs: {} }), notices = ref<Row[]>([]), rate = ref<number>()
let last: { up: number; at: number } | undefined

async function load() {
  const [h, b] = await Promise.all([get('/home'), get('/device/board')])
  if (h.runtime) {
    const now = Date.now()
    if (last && now > last.at) rate.value = Math.max(0, ((h.runtime.up - last.up) * 1000) / (now - last.at))
    last = { up: h.runtime.up, at: now }
  }
  d.value = h
  board.value = b
}
async function loadAlerts() {
  if (can('alert:read')) alerts.value = await get('/e/alert', { 'f.status.in': 'open,doing', size: 8 })
}
void load()
void loadAlerts()
get('/notices').then((l) => (notices.value = l.slice(0, 3)))
const id = setInterval(() => !document.hidden && void load(), 15000)
onBeforeUnmount(() => clearInterval(id))
live({ kinds: ['alert'], on: (m) => m.kind === 'alert' && (void loadAlerts(), void load()), back: () => void loadAlerts() })

const n = (s: string) => d.value?.states.find((x: Row) => x.k === s)?.n || 0
const total = computed(() => (d.value?.states || []).reduce((a: number, x: Row) => a + x.n, 0))
const cells = computed<Cell[]>(() => board.value.rows.map((x: Row) => ({ id: x.id, name: x.name, state: x.state, alarm: x.alarm, sub: (x.alarm ? t('有告警') + '，' : '') + label('device_state', x.state) })))
const trend = computed(() => (c: any, s: string[]) => ({
  legend: { data: [t('告警'), t('设备事件')] },
  xAxis: { type: 'category', data: d.value?.trend.map((x: Row) => x.day) || [] },
  yAxis: { type: 'value', splitNumber: 3, minInterval: 1 },
  tooltip: { trigger: 'axis', axisPointer: { type: 'shadow', shadowStyle: { color: c.line, opacity: 0.35 } }, formatter: (a: any[]) => `<div style="opacity:.7">${esc(a[0].axisValue)}</div>` + a.map((x) => tipRow(x.color, num(x.value), x.seriesName)).join('') },
  series: [{ name: t('告警'), type: 'bar', barMaxWidth: 18, barGap: '15%', itemStyle: { color: s[1], borderRadius: [4, 4, 0, 0] }, data: d.value?.trend.map((x: Row) => x.alerts) },
    { name: t('设备事件'), type: 'bar', barMaxWidth: 18, itemStyle: { color: s[0], borderRadius: [4, 4, 0, 0] }, data: d.value?.trend.map((x: Row) => x.events) }],
}))
</script>

<template>
  <div class="page home">
    <el-alert v-for="x in notices" :key="x.id" :title="x.title" :description="x.content" type="info" show-icon class="wide" />
    <section class="panel hive-box">
      <div class="nums">
        <button @click="router.push('/devices')"><b>{{ num(total) }}</b><span>{{ many('设备') }}</span></button>
        <button class="on" @click="router.push('/devices?state=online')"><b>{{ num(n('online')) }}</b><span>{{ $t('在线') }}</span></button>
        <button class="off" @click="router.push('/devices?state=offline')"><b>{{ num(n('offline')) }}</b><span>{{ $t('离线') }}</span></button>
        <button class="never" @click="router.push('/devices?state=never')"><b>{{ num(n('never')) }}</b><span>{{ $t('未激活') }}</span></button>
        <button v-if="can('alert:read')" class="bad" @click="router.push('/alerts')"><b>{{ num(d?.openAlerts || 0) }}</b><span>{{ $t('待处理告警') }}</span></button>
      </div>
      <Hive v-if="cells.length" :cells="cells" @pick="(c) => router.push('/device/' + c.id)" />
      <div v-else-if="d" class="start">
        <h3>{{ $t('接入第一台设备') }}</h3>
        <ol>
          <li>{{ $t('建一个产品：可以从模板里选，也可以自己写物模型。') }}</li>
          <li>{{ $t('在产品下添加设备，得到设备编号和密钥。') }}</li>
          <li>{{ $t('按产品页的“接入方式”把设备连上来，数据就会出现在这里。') }}</li>
        </ol>
        <el-button v-if="can('product:create')" type="primary" @click="router.push('/products')">{{ $t('去建产品') }}</el-button>
      </div>
      <p v-if="board.total > cells.length" class="hint">{{ $t('共 {0} 台，这里画了 {1} 台，有告警和离线的排在前面。', num(board.total), num(cells.length)) }}</p>
    </section>

    <section v-if="can('alert:read')" class="panel pad side">
      <div class="head"><h3 class="grow">{{ $t('待处理告警') }}</h3><router-link to="/alerts" class="small">{{ $t('全部') }}</router-link></div>
      <div v-if="!alerts.rows.length" class="empty">{{ $t('现在没有待处理的告警') }}</div>
      <router-link v-for="a in alerts.rows" :key="a.id" :to="'/alerts?id=' + a.id" class="alarm">
        <Tone of="alert_level" :v="a.level" /><span class="cut">{{ a.name }}</span><small>{{ ago(a.createdAt) }}</small>
        <p class="cut">{{ alerts.refs.device?.[a.deviceId] }}　{{ a.detail }}</p>
      </router-link>
    </section>

    <section class="panel pad col">
      <div class="head"><h3>{{ $t('最近 7 天') }}</h3></div>
      <Chart v-if="d" :option="trend" height="100%" class="fill" />
    </section>
    <section class="panel pad side">
      <div class="head"><h3>{{ $t('各产品在线情况') }}</h3></div>
      <div v-if="!d?.products.length" class="empty">{{ $t('还没有设备') }}</div>
      <div v-for="x in d?.products || []" :key="x.id" class="prod" :title="$t('在线 {0} 台，共 {1} 台', x.online, x.n)">
        <span class="cut">{{ d!.productNames[x.id] || '#' + x.id }}</span><span class="track"><i :style="{ width: (x.online * 100) / x.n + '%' }" /></span><b>{{ x.online }}<small>/{{ x.n }}</small></b>
      </div>
    </section>

    <section v-if="d" class="panel pad wide row wrap facts">
      <span>{{ many('产品') }} <b>{{ num(d.productCount) }}</b></span><span>{{ $t('今天下发指令') }} <b>{{ num(d.commandsToday) }}</b></span><span>{{ $t('7 天内告警') }} <b>{{ num(d.alerts7) }}</b></span>
      <template v-if="d.runtime">
        <span>{{ $t('每秒收到消息') }} <b>{{ rate === undefined ? '–' : num(rate, 1) }}</b></span><span>{{ $t('启动后收到消息') }} <b>{{ num(d.runtime.up) }}</b></span><span>{{ $t('处理出错') }} <b>{{ num(d.runtime.errors) }}</b></span>
      </template>
      <span class="grow" /><span class="dim">{{ S.pub.title }} v{{ S.pub.version }}</span>
    </section>
  </div>
</template>

<style scoped>
.home { display: grid; grid-template-columns: minmax(0, 1fr) 380px; gap: 16px; }
.wide { grid-column: 1 / -1; }
.hive-box { padding: 18px 20px 20px; min-height: 300px; }
.col { display: flex; flex-direction: column; } .fill { flex: 1 1 0; min-height: 220px; }
.nums { display: flex; flex-wrap: wrap; gap: 6px 34px; margin-bottom: 20px; }
.nums button { border: 0; background: none; padding: 0; text-align: left; cursor: pointer; color: var(--text); font: inherit; }
.nums b { display: block; font: 600 34px/1.1 var(--num); }
.nums span { color: var(--dim); }
.nums span::before { content: ''; display: inline-block; width: 9px; height: 9px; margin-right: 7px; clip-path: polygon(50% 0, 100% 25%, 100% 75%, 50% 100%, 0 75%, 0 25%); background: var(--honey); }
.on span::before { background: var(--on) !important; } .off span::before { background: var(--off) !important; } .never span::before { background: var(--never) !important; } .bad span::before { background: var(--bad) !important; }
.nums button:hover span { color: var(--text); text-decoration: underline; }
.start { max-width: 560px; } .start h3 { font-size: 20px; } .start ol { padding-left: 20px; line-height: 2.1; color: var(--dim); }
.alarm { display: grid; grid-template-columns: auto 1fr auto; gap: 1px 10px; padding: 9px 0; border-top: 1px solid var(--line); color: var(--text); }
.alarm:hover { text-decoration: none; background: var(--panel-2); }
.alarm p { grid-column: 1 / -1; color: var(--dim); font-size: 12.5px; }
.alarm small { color: var(--faint); }
.prod { display: grid; grid-template-columns: 130px 1fr 64px; align-items: center; gap: 12px; padding: 6px 0; }
.prod b { text-align: right; font: 600 15px var(--num); } .prod small { color: var(--dim); font-weight: 500; }
.track { height: 8px; border-radius: 4px; background: var(--el-fill-color); overflow: hidden; } .track i { display: block; height: 100%; border-radius: 4px; background: var(--on); }
.facts { gap: 6px 30px; color: var(--dim); } .facts b { color: var(--text); font: 600 16px var(--num); margin-left: 5px; }
@media (max-width: 1100px) { .home { grid-template-columns: minmax(0, 1fr); } }
</style>
