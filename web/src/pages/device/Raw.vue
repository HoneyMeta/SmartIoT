<script setup lang="ts">
// What the device really sent and got, for the first connection and for faults. Recording is off by default and ends by itself.
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import CommandDialog from '../../comp/CommandDialog.vue'
import Tone from '../../comp/Tone.vue'
import ValueInput from '../../comp/ValueInput.vue'
import { get, post, type Row } from '../../lib/api'
import { clock, dur, pretty, time } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { live } from '../../lib/live'
import { blank, type TSL } from '../../lib/tsl'
import { action, bad, ok, show } from '../../lib/ui'

const p = defineProps<{ id: number; tsl: TSL; until: number }>()
const emit = defineEmits<{ changed: [] }>()
const rows = ref<Row[]>([]), end = ref(p.until), now = ref(Date.now() / 1000), more = ref(false), timer = setInterval(() => (now.value = Date.now() / 1000), 1000)
onBeforeUnmount(() => clearInterval(timer))
const on = computed(() => end.value > now.value)
async function load(before = 0) {
  try {
    const r = await get(`/device/${p.id}/raw`, { before })
    rows.value = before ? [...rows.value, ...r.rows] : r.rows
    more.value = r.rows.length === 100
    end.value = r.until
  } catch (e) { show(e) }
}
void load()
live({ devices: ref([p.id]), kinds: [], on: (m) => { if (m.kind === 'raw' && m.device === p.id) rows.value.unshift({ ...m.data, id: m.data.id || -Date.now() - Math.random() }) }, back: () => load() })
const [trace] = action(async (minutes: number) => { end.value = (await post(`/device/${p.id}/trace`, { minutes })).until; now.value = Date.now() / 1000; emit('changed') })
const spaced = (s: string) => s.replace(/(..)(?=.)/g, '$1 ')

const sim = reactive({ props: {} as Row, use: {} as Record<string, boolean>, event: '', data: {} as Row })
for (const x of p.tsl.properties) sim.props[x.id] = blank(x)
const ev = computed(() => p.tsl.events.find((e) => e.id === sim.event))
const [send, sending] = action(async () => {
  const props = Object.fromEntries(Object.entries(sim.props).filter(([k]) => sim.use[k]))
  if (!Object.keys(props).length && !sim.event) return bad(t('请勾选要上报的属性，或选一个事件'))
  await post(`/device/${p.id}/simulate`, { props, event: sim.event, data: sim.event ? sim.data : undefined })
  ok(t('已按设备上报处理'))
})
const raw = reactive({ text: '', hex: true }), answer = ref<Row>()
const [push, pushing] = action(async () => {
  if (!raw.text.trim()) return bad(t('请填写报文'))
  answer.value = await post(`/device/${p.id}/command`, { kind: 'raw', params: { data: raw.hex ? raw.text.replace(/\s+/g, '') : raw.text, hex: raw.hex }, wait: true })
})
</script>

<template>
  <div class="cols">
    <section class="panel">
      <div class="row wrap pad"><h3>{{ $t('原始报文') }}</h3>
        <template v-if="on"><Tone v="running" :text="$t('正在记录，还剩 {0}', dur(end - now))" /><el-button size="small" @click="trace(0)">{{ $t('停止') }}</el-button></template>
        <template v-else><span class="dim small grow">{{ $t('平时不记录。打开后，设备收发的每一包都会显示在这里。') }}</span><el-button v-for="m in [10, 60, 1440]" :key="m" size="small" @click="trace(m)">{{ $t('记录 {0}', dur(m * 60)) }}</el-button></template></div>
      <div v-if="!rows.length" class="empty">{{ $t('还没有记录') }}</div>
      <div v-for="r in rows" :key="r.id" class="msg" :class="r.dir">
        <div class="row small dim"><b>{{ r.dir === 'up' ? $t('收') : $t('发') }}</b><span :title="time(r.createdAt)">{{ clock(r.createdAt) }}</span><span>{{ r.transport }}</span><span class="mono cut">{{ r.topic }}</span></div>
        <pre>{{ r.hex ? spaced(r.payload) : r.payload }}</pre>
        <pre v-if="r.result && r.result !== 'null'" class="res">{{ pretty(r.result) }}</pre><p v-if="r.error" class="err">{{ r.error }}</p>
      </div>
      <div v-if="more" style="text-align: center; padding: 12px"><el-button size="small" @click="load(rows[rows.length - 1].id)">{{ $t('更早的') }}</el-button></div>
    </section>
    <aside>
      <section class="panel pad"><div class="head"><h3>{{ $t('下发原始报文') }}</h3></div>
        <el-input v-model="raw.text" type="textarea" :autosize="{ minRows: 2, maxRows: 8 }" class="mono" :placeholder="raw.hex ? '01 03 00 00 00 02 C4 0B' : 'AT+STATUS?'" />
        <div class="row" style="margin-top: 10px"><el-checkbox v-model="raw.hex">{{ $t('十六进制') }}</el-checkbox><span class="grow" /><el-button type="primary" :loading="pushing" @click="push">{{ $t('下发') }}</el-button></div>
        <el-alert v-if="answer" :type="answer.status === 'ok' || answer.status === 'sent' ? 'success' : 'error'" :closable="false" style="margin-top: 10px" :title="answer.error || (answer.result ? pretty(answer.result) : $t('已下发'))" /></section>
      <section class="panel pad"><div class="head"><h3>{{ $t('模拟上报') }}</h3></div><p class="hint" style="margin: -6px 0 10px">{{ $t('不接设备也能试告警、场景和画面。数据会按真的上报处理并存下来。') }}</p>
        <div v-for="x in tsl.properties" :key="x.id" class="sim"><el-checkbox v-model="sim.use[x.id]">{{ x.name }}</el-checkbox><ValueInput v-if="sim.use[x.id]" v-model="sim.props[x.id]" :prop="x" size="small" /></div>
        <template v-if="tsl.events.length"><el-select v-model="sim.event" clearable :placeholder="$t('同时上报一个事件')" style="margin: 8px 0"><el-option v-for="e in tsl.events" :key="e.id" :value="e.id" :label="e.name" /></el-select>
          <div v-for="x in ev?.output || []" :key="x.id" class="sim"><span>{{ x.name }}</span><ValueInput v-model="sim.data[x.id]" :prop="x" size="small" /></div></template>
        <el-button type="primary" plain :loading="sending" style="margin-top: 8px" @click="send">{{ $t('上报') }}</el-button></section>
    </aside>
    <CommandDialog :devices="[id]" />
  </div>
</template>

<style scoped>
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 360px; gap: 14px; align-items: start; } aside { display: grid; gap: 14px; }
h3 { font-size: 15px; }
.msg { padding: 9px 18px; border-top: 1px solid var(--line); } .msg b { color: var(--info); } .msg.down b { color: var(--hot); }
.msg pre { margin-top: 4px; max-height: 220px; overflow: auto; } .res { color: var(--dim); padding-left: 10px; border-left: 2px solid var(--line); } .err { color: var(--bad); font-size: 12.5px; margin-top: 4px; }
.sim { padding: 3px 0; }
@media (max-width: 1000px) { .cols { grid-template-columns: minmax(0, 1fr); } }
</style>
