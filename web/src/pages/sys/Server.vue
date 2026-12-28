<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { get, type Row } from '../../lib/api'
import { ago, dur, num, time } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { show } from '../../lib/ui'

const s = ref<Row>(), rate = ref<{ up: number; down: number }>()
let last: { at: number; up: number; down: number } | undefined, timer = 0
async function load() {
  try {
    const a = await get('/server'), at = Date.now(), d = a.devices || {}
    if (last && at > last.at) rate.value = { up: Math.max(0, (d.up - last.up) / ((at - last.at) / 1000)), down: Math.max(0, (d.down - last.down) / ((at - last.at) / 1000)) }
    last = { at, up: d.up, down: d.down }
    s.value = a
  } catch (e) { clearInterval(timer); show(e) }
}
void load()
timer = window.setInterval(() => document.visibilityState === 'visible' && void load(), 5000)
onBeforeUnmount(() => clearInterval(timer))
const gauges = computed(() => { const x = s.value; return x ? [{ name: t('处理器'), pct: x.cpuPct || 0, sub: t('{0} 核', x.cpus) }, { name: t('内存'), pct: x.memPct || 0, sub: `${num(x.memUsedMB / 1024, 1)} / ${num(x.memTotalMB / 1024, 1)} GB` }, { name: t('磁盘'), pct: x.diskPct || 0, sub: t('剩余 {0} GB', x.diskFreeGB) }] : [] })
const tone = (p: number) => (p >= 90 ? 'var(--bad)' : p >= 75 ? 'var(--warn)' : 'var(--el-color-primary)')
const queues = computed(() => {
  const d = s.value?.devices || {}
  return [
    { label: t('设备上行'), value: d.incoming, capacity: d.capacity, hot: d.hotPct, hint: t('检查上报频率、规则耗时和热点设备。') },
    { label: t('历史写入'), value: d.tsQueue, capacity: d.tsCapacity, hot: Math.floor(100 * (d.tsQueue || 0) / (d.tsCapacity || 1)), hint: t('检查历史库连接和磁盘写入速度。') },
  ]
})
const secs = (v: any) => (Date.now() - +new Date(v)) / 1000
</script>

<template>
  <div v-if="s" class="page"><div class="top"><div v-for="g in gauges" :key="g.name" class="panel pad g"><small>{{ g.name }}</small><b>{{ Math.round(g.pct) }}<i>%</i></b><div class="bar"><i :style="{ width: Math.min(100, g.pct) + '%', background: tone(g.pct) }" /></div><em>{{ g.sub }}</em></div>
      <div class="panel pad g"><small>{{ $t('收到消息') }}</small><b>{{ rate ? num(rate.up, 1) : '…' }}<i> {{ $t('条/秒') }}</i></b><em>{{ $t('累计 {0}', num(s.devices?.up)) }}</em></div><div class="panel pad g"><small>{{ $t('下发指令') }}</small><b>{{ rate ? num(rate.down, 1) : '…' }}<i> {{ $t('条/秒') }}</i></b><em>{{ $t('累计 {0}', num(s.devices?.down)) }}</em></div></div>
    <div class="cols"><section class="panel pad"><h3>{{ $t('平台') }}</h3><div class="kv"><span>{{ $t('版本') }}</span><b>{{ s.version }}</b><span>{{ $t('已运行') }}</span><span :title="time(s.started)">{{ dur(secs(s.started)) }}</span><span>{{ $t('在线设备') }}</span><span>{{ num(s.devices?.online) }}</span><span>{{ $t('MQTT 连接') }}</span><span>{{ num(s.mqttClients) }}</span><span>{{ $t('等待写入的数据') }}</span><span>{{ num(s.devices?.tsQueue) }}</span><span>{{ $t('处理出错') }}</span><span>{{ num(s.devices?.errors) }}</span><span>{{ $t('平台占用内存') }}</span><span>{{ num(s.heapMB) }} MB</span></div></section>
      <section class="panel pad"><h3>{{ $t('环境') }}</h3><div class="kv"><span>{{ $t('主机') }}</span><span>{{ s.host }}</span><span>{{ $t('系统') }}</span><span>{{ s.platform }}（{{ s.os }}）</span><span>{{ $t('数据库') }}</span><span>{{ s.database }}<template v-if="s.dbMB !== undefined">　{{ s.dbMB }} MB</template></span><span>{{ $t('数据库连接') }}</span><span>{{ $t('{0} 个，{1} 个在用', s.dbConns, s.dbInUse) }}</span><span>{{ $t('数据目录') }}</span><span class="mono" style="word-break: break-all">{{ s.data }}</span></div></section></div>
    <section class="panel pad diagnostics">
      <div class="row analysis-head">
        <h3>{{ $t('队列与连接等待') }}</h3>
      </div>
      <div class="queues">
        <div v-for="q in queues" :key="q.label">
          <div class="row"><span>{{ q.label }}</span><b>{{ num(q.value || 0) }} / {{ num(q.capacity || 0) }}</b></div>
          <div class="bar"><i :style="{ width: (q.hot || 0) + '%', background: tone(q.hot || 0) }" /></div>
          <span class="dim small">{{ q.capacity ? $t('最忙队列已用 {0}%', q.hot) : $t('未启用') }}</span>
          <p v-if="q.hot >= 75" class="caution">{{ q.hint }}</p>
        </div>
      </div>
      <p class="dim small">{{ $t('数据库累计等待 {0} 次，共 {1} 毫秒', num(s.dbWaits), num(s.dbWaitMs)) }}</p>
    </section>
    <section v-if="s.activity" class="panel diagnostics">
      <div class="pad">
        <h3>{{ $t('慢请求与服务错误') }}</h3>
        <p>{{ $t('本节点近 {0} 分钟共 {1} 次请求，耗时至少 1 秒的有 {2} 次，服务错误有 {3} 次。', s.activity.minutes, num(s.activity.calls), num(s.activity.slow), num(s.activity.failures)) }}</p>
        <span class="dim small">{{ $t('按接口模板汇总普通请求，显示错误或慢请求最多的 20 个接口。文件和持续连接不计入。') }}</span>
      </div>
      <el-table v-if="s.activity.routes.length" :data="s.activity.routes">
        <el-table-column prop="pattern" :label="$t('接口模板')" min-width="236" />
        <el-table-column prop="calls" :label="$t('请求数')" width="95" />
        <el-table-column prop="slow" :label="$t('慢请求')" width="95" />
        <el-table-column prop="failures" label="5xx" width="76" />
        <el-table-column :label="$t('平均耗时')" width="112"><template #default="{ row }">{{ num(row.avgMs, 1) }} ms</template></el-table-column>
        <el-table-column :label="$t('最长耗时')" width="112"><template #default="{ row }">{{ num(row.maxMs) }} ms</template></el-table-column>
        <el-table-column :label="$t('最近异常')" width="145"><template #default="{ row }">{{ ago(row.lastIssue) }}</template></el-table-column>
      </el-table>
    </section>
  </div>
</template>

<style scoped>
.top { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 14px; } .g { display: grid; gap: 4px; align-content: start; } .g small, .g em { color: var(--dim); font-style: normal; font-size: 13px; } .g b { font: 600 30px/1.15 var(--num); } .g b i { font-size: 15px; font-style: normal; font-weight: 500; color: var(--dim); } .bar { height: 5px; border-radius: 3px; background: var(--panel-2); overflow: hidden; } .bar i { display: block; height: 100%; border-radius: 3px; transition: width .4s; }
.diagnostics { margin-top: 14px; }
.diagnostics p { margin: 8px 0; }
.analysis-head { flex-wrap: wrap; gap: 8px; margin-bottom: 14px; }
.analysis-head h3 { margin: 0; }
.queues { display: grid; gap: 22px; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); }
.queues .bar { margin: 9px 0 3px; }
.queues b { font: 500 14px var(--num); }
.caution { color: var(--bad); }
.cols { display: grid; grid-template-columns: 1fr 1fr; gap: 14px; margin-top: 14px; } h3 { font-size: 15px; font-weight: 600; margin-bottom: 14px; } @media (max-width: 860px) { .cols { grid-template-columns: 1fr; } }
</style>
