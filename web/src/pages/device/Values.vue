<script setup lang="ts">
// Current values as tiles, functions on the right. A value that was set but not yet confirmed says so.
import { Operation, TrendCharts } from '@element-plus/icons-vue'
import { computed, inject, onBeforeUnmount, ref, type Ref } from 'vue'
import CommandDialog from '../../comp/CommandDialog.vue'
import History from '../../comp/History.vue'
import Tone from '../../comp/Tone.vue'
import { post, type Row } from '../../lib/api'
import { ago, clock, time } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { drawable, text, withUnit, type Prop, type TSL } from '../../lib/tsl'
import { action, ok } from '../../lib/ui'

const p = defineProps<{ d: Row; tsl: TSL }>()
const emit = defineEmits<{ history: [id: string] }>()
const cmd = ref<InstanceType<typeof CommandDialog>>(), cmds = inject<Ref<Row[]>>('cmds', ref([]))
const now = ref(Date.now()), timer = setInterval(() => (now.value = Date.now()), 20000)
onBeforeUnmount(() => clearInterval(timer))
const main = computed(() => p.tsl.properties.filter((x) => !['object', 'array'].includes(x.type))), rest = computed(() => p.tsl.properties.filter((x) => ['object', 'array'].includes(x.type)))
const curves = computed(() => p.tsl.properties.filter((x) => x.chart && drawable(x)).slice(0, 4)), to = new Date().toISOString(), from = new Date(Date.now() - 86400000).toISOString()
const val = (x: Prop) => p.d.reported?.[x.id]
const want = (x: Prop) => {
  const w = p.d.desired?.[x.id]
  return w && JSON.stringify(w.v) !== JSON.stringify(val(x)?.v) ? w.v : undefined
}
const pct = (x: Prop) => { const v = val(x)?.v; return typeof v === 'number' && x.min !== undefined && x.max !== undefined && x.max > x.min ? Math.max(0, Math.min(100, ((v - x.min) * 100) / (x.max - x.min))) : undefined }
const long = (x: Prop) => { const s = text(x, val(x)?.v); return s.length > 12 }
const [flip, flipping] = action(async (x: Prop, v: boolean) => {
  const c = await post(`/device/${p.d.device.id}/command`, { kind: 'property', params: { [x.id]: v }, wait: true })
  if (c.status === 'ok') ok(t('设备已执行'))
  else throw new Error(c.error || t('设备没有确认'))
})
const names = (c: Row) => (c.kind === 'service' ? p.tsl.services.find((s) => s.id === c.ident)?.name || c.ident : Object.keys(c.params || {}).map((k) => p.tsl.properties.find((x) => x.id === k)?.name || k).join('、') || t('原始报文'))
</script>

<template>
  <div class="cols">
    <div>
      <div v-if="!tsl.properties.length" class="panel empty">{{ $t('这个产品还没有物模型。到产品页面加上属性，平台才知道怎么显示数据。') }}</div>
      <div class="tiles">
        <article v-for="x in main" :key="x.id" class="tile" :class="{ blank: !val(x) }">
          <header><span class="cut" :title="x.desc || x.name">{{ x.name }}</span>
            <button v-if="drawable(x)" :title="$t('历史曲线')" @click="emit('history', x.id)"><el-icon><TrendCharts /></el-icon></button>
            <button v-if="x.write && d.control && x.type !== 'bool'" :title="$t('设定')" @click="cmd!.open({ prop: x }, val(x)?.v)"><el-icon><Operation /></el-icon></button></header>
          <div class="v" :class="{ long: long(x) }"><b>{{ text(x, val(x)?.v) }}</b><small v-if="x.unit && val(x)">{{ x.unit }}</small>
            <el-switch v-if="x.type === 'bool' && x.write && d.control" :model-value="!!val(x)?.v" :loading="flipping" @change="(v: any) => flip(x, v)" /></div>
          <div v-if="pct(x) !== undefined" class="gauge"><i :style="{ width: pct(x) + '%' }" /></div>
          <footer><template v-if="want(x) !== undefined"><span class="want">{{ $t('已设为 {0}，等设备确认', withUnit(x, want(x))) }}</span></template><span v-else-if="val(x)" :title="time(val(x).t)">{{ now && ago(val(x).t) }}</span><span v-else>{{ $t('还没有上报') }}</span></footer>
        </article>
      </div>
      <section v-if="curves.length" class="panel pad" style="margin-top: 14px"><div class="head"><h3>{{ $t('最近 24 小时') }}</h3></div><div class="curves"><History v-for="x in curves" :key="x.id" :device="d.device.id" :props="[x]" :from="from" :to="to" height="170px" /></div></section>
      <section v-for="x in rest" :key="x.id" class="panel pad" style="margin-top: 14px">
        <div class="head"><h3>{{ x.name }}</h3><span class="dim small">{{ val(x) ? ago(val(x).t) : $t('还没有上报') }}</span><span class="grow" /><el-button v-if="x.write && d.control" size="small" @click="cmd!.open({ prop: x }, val(x)?.v)">{{ $t('设定') }}</el-button></div>
        <div v-if="x.type === 'object' && x.fields?.length" class="kv"><template v-for="f in x.fields" :key="f.id"><span>{{ f.name }}</span><b>{{ withUnit(f, val(x)?.v?.[f.id]) }}</b></template></div>
        <pre v-else>{{ val(x) ? JSON.stringify(val(x).v, null, 1) : '–' }}</pre>
      </section>
    </div>
    <aside>
      <section v-if="tsl.services.length && d.control" class="panel pad"><div class="head"><h3>{{ $t('功能') }}</h3></div>
        <div class="fns"><el-button v-for="s in tsl.services" :key="s.id" :type="s.danger ? 'danger' : 'default'" :plain="s.danger" :title="s.desc" @click="cmd!.open({ service: s })">{{ s.name }}</el-button></div></section>
      <section v-if="cmds.length" class="panel pad"><div class="head"><h3>{{ $t('刚才的指令') }}</h3></div>
        <div v-for="c in cmds" :key="c.id" class="cmd"><div class="row"><b class="cut grow">{{ names(c) }}</b><Tone of="cmd_status" :v="c.status" /></div><div class="dim small">{{ clock(c.createdAt) }} {{ c.username }}<span v-if="c.error"> · {{ c.error }}</span></div></div></section>
    </aside>
    <CommandDialog ref="cmd" :devices="[d.device.id]" :offline="d.state !== 'online'" />
  </div>
</template>

<style scoped>
.cols { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 14px; align-items: start; } .cols > :only-child { grid-column: 1 / -1; }
aside { width: 290px; display: grid; gap: 14px; } aside:empty { display: none; }
.tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(196px, 1fr)); gap: 12px; }
.tile { background: var(--panel); border: 1px solid var(--line); border-radius: 10px; padding: 12px 14px 10px; min-width: 0; display: flex; flex-direction: column; }
.tile header { display: flex; align-items: center; gap: 4px; color: var(--dim); font-size: 13px; height: 22px; } .tile header span { flex: 1; }
.tile header button { border: 0; background: none; padding: 3px; color: var(--faint); cursor: pointer; line-height: 1; border-radius: 4px; } .tile header button:hover { color: var(--el-color-primary); background: var(--panel-2); }
.v { display: flex; align-items: baseline; gap: 6px; margin: 6px 0 4px; min-height: 36px; } .v b { font: 600 29px/1.2 var(--num); overflow-wrap: anywhere; } .v.long b { font-size: 17px; } .v small { color: var(--dim); font-size: 13.5px; }
.v .el-switch { margin-left: auto; align-self: center; }
.gauge { height: 4px; border-radius: 2px; background: var(--line); overflow: hidden; margin: 2px 0 6px; } .gauge i { display: block; height: 100%; background: var(--el-color-primary); border-radius: 2px; transition: width .4s; }
.tile footer { margin-top: auto; font-size: 12px; color: var(--faint); } .want { color: var(--warn); }
.blank .v b { color: var(--faint); }

.curves { display: grid; grid-template-columns: repeat(auto-fit, minmax(380px, 1fr)); gap: 0 26px; }
.fns { display: flex; flex-wrap: wrap; gap: 8px; } .fns .el-button { margin: 0; }
.cmd { padding: 7px 0; } .cmd + .cmd { border-top: 1px solid var(--line); } .cmd b { font-weight: 500; }
@media (max-width: 900px) { .cols { grid-template-columns: minmax(0, 1fr); } aside { width: auto; } .tiles { grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); } .v b { font-size: 24px; } }
</style>
