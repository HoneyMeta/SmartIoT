<script setup lang="ts">
// Settings of one step of a scene, for the form editor and for the canvas.
import { Delete, Plus } from '@element-plus/icons-vue'
import { computed } from 'vue'
import type { Row } from '../lib/api'
import { deviceModel, modelOf, opNames, productModel, statNames } from '../lib/rules'
import { opts } from '../lib/store'
import { blank, type Prop } from '../lib/tsl'
import Code from './Code.vue'
import Conds from './Conds.vue'
import Cron from './Cron.vue'
import Kv from './Kv.vue'
import RefSelect from './RefSelect.vue'
import ValueInput from './ValueInput.vue'

const p = defineProps<{ type: string; product?: number; first?: number }>()
const d = defineModel<Row>({ required: true })
const set = (x: Row) => (d.value = { ...d.value, ...x })
const m = computed(() => (d.value.device ? deviceModel(d.value.device) : p.product ? productModel(p.product) : deviceModel(p.first)))
const writable = computed(() => m.value.properties.filter((x) => x.write)), service = computed(() => m.value.services.find((x) => x.id === d.value.ident))
const isExpr = (v: any) => typeof v === 'string' && /^\s*=|\$\{/.test(v)
const toggle = (x: Prop, on: boolean) => { const q = { ...d.value.params }; if (on) q[x.id] = blank(x); else delete q[x.id]; set({ params: q }) }
const param = (k: string, v: any) => set({ params: { ...d.value.params, [k]: v } })
const units: [number, string][] = [[1, '秒'], [60, '分'], [3600, '小时'], [86400, '天']]
const unit = (s: number) => [...units].reverse().find(([n]) => s && s % n === 0)?.[0] || 1
const cases = computed(() => (d.value.cases || []) as Row[])
const setCase = (i: number, x: Row) => set({ cases: cases.value.map((c, n) => (n === i ? { ...c, ...x } : c)) })
const body = (v: any) => (typeof v === 'string' ? v : v ? JSON.stringify(v, null, 2) : '')
const levels = opts('alert_level')
</script>

<template>
  <div class="nf">
    <template v-if="type === 'trigger.device'">
      <el-form-item :label="$t('哪些设备')"><RefSelect :model-value="d.product" entity="product" :placeholder="$t('选产品')" @update:model-value="(v: any) => set({ product: v || 0, devices: [], event: '', conds: { match: 'all', items: [] } })" /><RefSelect style="margin-top: 8px" :model-value="d.devices" entity="device" multiple :filter="d.product ? { productId: d.product } : undefined" :placeholder="d.product ? $t('不选就是这个产品的全部设备') : $t('或者直接选设备')" @update:model-value="(v: any) => set({ devices: v })" /><RefSelect style="margin-top: 8px" :model-value="d.group" entity="device_group" :placeholder="$t('只要某个分组的（可不选）')" @update:model-value="(v: any) => set({ group: v || 0 })" /></el-form-item>
      <el-form-item :label="$t('什么时候')"><el-radio-group :model-value="d.on" @change="(v: any) => set({ on: v })"><el-radio-button value="props">{{ $t('上报数据') }}</el-radio-button><el-radio-button value="event">{{ $t('发生事件') }}</el-radio-button><el-radio-button value="online">{{ $t('上线') }}</el-radio-button><el-radio-button value="offline">{{ $t('离线') }}</el-radio-button></el-radio-group></el-form-item>
      <el-form-item v-if="d.on === 'event'" :label="$t('事件')"><el-select :model-value="d.event" filterable allow-create @change="(v: any) => set({ event: v })"><el-option v-for="e in modelOf(0, d.product, d.devices?.[0]).events" :key="e.id" :value="e.id" :label="e.name" /></el-select></el-form-item>
      <el-form-item v-if="d.on === 'props' || d.on === 'event'" :label="d.on === 'props' ? $t('数据满足（不填就是每次上报）') : $t('并且（可不填）')"><Conds :model-value="d.conds" :product="d.product" :first="d.devices?.[0]" :event="d.event" :types="d.on === 'event' ? ['event', 'prop', 'time', 'expr'] : ['prop', 'time', 'expr']" :others="false" @update:model-value="(v: any) => set({ conds: v })" /></el-form-item>
      <el-form-item v-if="d.on === 'props' && d.conds?.items?.length"><el-checkbox :model-value="!!d.every" @change="(v: any) => set({ every: v })">{{ $t('每次上报满足都执行（不勾：从不满足变成满足时执行一次）') }}</el-checkbox></el-form-item>
    </template>
    <el-form-item v-else-if="type === 'trigger.timer'" :label="$t('执行时间')"><Cron :model-value="d.cron" @update:model-value="(v: any) => set({ cron: v })" /></el-form-item>
    <template v-else-if="type === 'trigger.alert'">
      <el-form-item :label="$t('什么时候')"><el-radio-group :model-value="d.when || 'raise'" @change="(v: any) => set({ when: v })"><el-radio-button value="raise">{{ $t('告警发生') }}</el-radio-button><el-radio-button value="recover">{{ $t('告警恢复') }}</el-radio-button><el-radio-button value="both">{{ $t('都要') }}</el-radio-button></el-radio-group></el-form-item>
      <el-form-item :label="$t('告警规则（不选就是全部）')"><RefSelect :model-value="d.rules" entity="alert_rule" multiple @update:model-value="(v: any) => set({ rules: v })" /></el-form-item>
      <el-form-item :label="$t('级别（不选就是全部）')"><el-checkbox-group :model-value="d.levels || []" @change="(v: any) => set({ levels: v })"><el-checkbox v-for="l in levels" :key="l.value" :value="l.value">{{ l.label }}</el-checkbox></el-checkbox-group></el-form-item>
    </template>
    <p v-else-if="type === 'trigger.manual'" class="dim">{{ $t('在场景列表里点“执行”时开始。也可以由告警规则、其他场景来启动。') }}</p>

    <el-form-item v-else-if="type === 'cond'"><Conds :model-value="(d as any)" :product="product" :first="first" :types="['prop', 'state', 'time', 'var', 'expr']" @update:model-value="(v: any) => (d = v)" /></el-form-item>
    <template v-else-if="type === 'switch'">
      <el-form-item :label="$t('按什么分')"><el-input :model-value="d.value" class="mono" placeholder="= temp　${props.mode}　${vars.level}" @update:model-value="(v: any) => set({ value: v })" /></el-form-item>
      <el-form-item :label="$t('分支')"><div v-for="(c, i) in cases" :key="i" class="row" style="margin-bottom: 8px; width: 100%"><el-select :model-value="c.op" style="width: 104px; flex: none" @change="(v: any) => setCase(i, { op: v })"><el-option v-for="(l, o) in opNames" v-show="o !== 'changed'" :key="o" :value="o" :label="$t(l)" /></el-select><el-input :model-value="c.value" :placeholder="$t('值')" @update:model-value="(v: any) => setCase(i, { value: v !== '' && !isNaN(+v) ? +v : v })" /><el-input v-if="c.op === 'between' || c.op === 'outside'" :model-value="c.value2" @update:model-value="(v: any) => setCase(i, { value2: v !== '' && !isNaN(+v) ? +v : v })" /><el-input :model-value="c.port" :placeholder="$t('出口名')" style="width: 90px; flex: none" @update:model-value="(v: any) => setCase(i, { port: v })" /><el-button :icon="Delete" text @click="set({ cases: cases.filter((_, n) => n !== i) })" /></div><el-button :icon="Plus" size="small" @click="set({ cases: [...cases, { op: '==', value: '', port: String(cases.length + 1) }] })">{{ $t('加分支') }}</el-button></el-form-item>
    </template>
    <template v-else-if="['delay', 'throttle', 'count', 'stat'].includes(type)">
      <template v-if="type === 'stat'">
        <el-form-item :label="$t('设备')"><RefSelect :model-value="d.device" entity="device" :placeholder="$t('触发设备')" @update:model-value="(v: any) => set({ device: v || 0 })" /></el-form-item>
        <el-form-item :label="$t('属性')"><el-select :model-value="d.prop" filterable allow-create @change="(v: any) => set({ prop: v })"><el-option v-for="x in m.properties" :key="x.id" :value="x.id" :label="x.name" /></el-select></el-form-item>
        <el-form-item :label="$t('算什么')"><el-select :model-value="d.fn" @change="(v: any) => set({ fn: v })"><el-option v-for="[k, l] in Object.entries(statNames)" :key="k" :value="k" :label="$t(l)" /></el-select></el-form-item>
        <el-form-item :label="$t('结果存到变量')"><el-input :model-value="d.as" :placeholder="d.prop ? d.prop + '_' + d.fn : ''" class="mono" @update:model-value="(v: any) => set({ as: v })" /></el-form-item>
      </template>
      <el-form-item v-if="type === 'count'" :label="$t('次数')"><el-input-number :model-value="d.times" :min="2" :max="10000" @update:model-value="(v: any) => set({ times: v })" /></el-form-item>
      <el-form-item :label="type === 'delay' ? $t('等多久') : type === 'stat' ? $t('最近多长时间') : $t('时间范围')"><div class="row"><el-input-number :model-value="d.seconds / unit(d.seconds)" :min="0" :controls="false" style="width: 100px" @update:model-value="(v: any) => set({ seconds: (v || 0) * unit(d.seconds) })" /><el-select :model-value="unit(d.seconds)" style="width: 90px" @change="(v: number) => set({ seconds: (d.seconds / unit(d.seconds)) * v })"><el-option v-for="[n, l] in units" :key="n" :value="n" :label="$t(l)" /></el-select></div></el-form-item>
      <el-form-item v-if="type === 'throttle' || type === 'count'"><el-radio-group :model-value="d.per || 'device'" @change="(v: any) => set({ per: v })"><el-radio value="device">{{ $t('每台设备分开算') }}</el-radio><el-radio value="all">{{ $t('合在一起算') }}</el-radio></el-radio-group></el-form-item>
    </template>
    <template v-else-if="type === 'read'">
      <el-form-item :label="$t('设备')"><RefSelect :model-value="d.device" entity="device" :placeholder="$t('触发设备')" @update:model-value="(v: any) => set({ device: v || 0, props: {} })" /></el-form-item>
      <el-form-item :label="$t('要读的属性')"><el-select :model-value="Object.keys(d.props || {})" multiple filterable @change="(v: any) => set({ props: Object.fromEntries(v.map((k: string) => [k, d.props?.[k] || k])) })"><el-option v-for="x in m.properties" :key="x.id" :value="x.id" :label="x.name" /></el-select></el-form-item>
      <el-form-item v-if="Object.keys(d.props || {}).length" :label="$t('存到变量')"><div v-for="(v, k) in d.props" :key="k" class="row" style="margin-bottom: 6px"><span style="width: 120px" class="cut">{{ m.properties.find((x) => x.id === k)?.name || k }}</span><el-input :model-value="v" class="mono" @update:model-value="(x: any) => set({ props: { ...d.props, [k]: x } })" /></div></el-form-item>
    </template>
    <el-form-item v-else-if="type === 'set'" :label="$t('变量')"><Kv :model-value="d.vars" :names="[$t('变量名'), '= temp * 2']" @update:model-value="(v: any) => set({ vars: v })" /></el-form-item>
    <el-form-item v-else-if="type === 'script'"><Code :model-value="d.code" lang="js" height="280px" @update:model-value="(v: any) => set({ code: v })" /><div class="hint">{{ $t('返回消息对象继续往下；返回 false 或 null 到这里结束；返回里带 port 可以选出口。') }}</div></el-form-item>

    <template v-else-if="type === 'device'">
      <el-form-item :label="$t('设备')"><RefSelect :model-value="d.device" entity="device" :placeholder="$t('触发设备')" @update:model-value="(v: any) => set({ device: v || 0, params: {}, ident: '' })" /></el-form-item>
      <el-form-item><el-radio-group :model-value="d.kind" @change="(v: any) => set({ kind: v, params: {}, ident: '' })"><el-radio-button value="property">{{ $t('设置属性') }}</el-radio-button><el-radio-button value="service">{{ $t('调用功能') }}</el-radio-button></el-radio-group></el-form-item>
      <el-form-item v-if="d.kind === 'service'" :label="$t('功能')"><el-select :model-value="d.ident" @change="(v: any) => set({ ident: v, params: Object.fromEntries((m.services.find((s) => s.id === v)?.input || []).filter((x) => !x.optional).map((x) => [x.id, blank(x)])) })"><el-option v-for="x in m.services" :key="x.id" :value="x.id" :label="x.name" /></el-select></el-form-item>
      <p v-if="d.kind === 'property' && !writable.length" class="hint">{{ d.device || product || first ? $t('这个设备没有可以设置的属性') : $t('先选设备') }}</p>
      <div v-for="x in d.kind === 'service' ? service?.input || [] : writable" :key="x.id" class="par"><el-checkbox :model-value="d.params?.[x.id] !== undefined" @change="(v: any) => toggle(x, !!v)">{{ x.name }}</el-checkbox>
        <div v-if="d.params?.[x.id] !== undefined" class="row"><el-input v-if="isExpr(d.params[x.id])" :model-value="d.params[x.id]" class="mono" @update:model-value="(v: any) => param(x.id, v)" /><ValueInput v-else :model-value="d.params[x.id]" :prop="x" size="small" class="grow" @update:model-value="(v: any) => param(x.id, v)" /><button class="link small" @click.prevent="param(x.id, isExpr(d.params[x.id]) ? blank(x) : '= ')">{{ isExpr(d.params[x.id]) ? $t('固定值') : $t('用公式') }}</button></div></div>
      <el-form-item style="margin-top: 8px"><el-checkbox :model-value="!!d.wait" @change="(v: any) => set({ wait: v })">{{ $t('等设备回复再继续') }}</el-checkbox><el-checkbox :model-value="!!d.queue" @change="(v: any) => set({ queue: v })">{{ $t('设备离线时先存着') }}</el-checkbox></el-form-item>
    </template>
    <template v-else-if="type === 'notify'">
      <el-form-item :label="$t('通知模板')"><RefSelect :model-value="d.templates" entity="notify_template" multiple @update:model-value="(v: any) => set({ templates: v })" /><div class="hint">{{ $t('不选模板时发站内消息') }}</div></el-form-item>
      <el-form-item :label="$t('通知人')"><RefSelect :model-value="d.users" entity="user" multiple @update:model-value="(v: any) => set({ users: v })" /></el-form-item>
      <el-form-item :label="$t('标题')"><el-input :model-value="d.title" @update:model-value="(v: any) => set({ title: v })" /></el-form-item><el-form-item :label="$t('内容')"><el-input :model-value="d.content" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" placeholder="${name} 的温度是 ${props.temp}" @update:model-value="(v: any) => set({ content: v })" /></el-form-item>
    </template>
    <template v-else-if="type === 'alert'">
      <el-form-item :label="$t('设备')"><RefSelect :model-value="d.device" entity="device" :placeholder="$t('触发设备')" @update:model-value="(v: any) => set({ device: v || 0 })" /></el-form-item>
      <template v-if="type === 'alert'"><el-form-item :label="$t('告警名称')" required><el-input :model-value="d.name" @update:model-value="(v: any) => set({ name: v })" /></el-form-item><el-form-item :label="$t('级别')"><el-radio-group :model-value="d.level" @change="(v: any) => set({ level: v })"><el-radio-button v-for="l in levels" :key="l.value" :value="l.value">{{ l.label }}</el-radio-button></el-radio-group></el-form-item><el-form-item :label="$t('内容')"><el-input :model-value="d.detail" type="textarea" @update:model-value="(v: any) => set({ detail: v })" /></el-form-item></template>
    </template>
    <template v-else-if="type === 'http'">
      <el-form-item :label="$t('地址')" required><div class="row" style="width: 100%"><el-select :model-value="d.method" style="width: 100px; flex: none" @change="(v: any) => set({ method: v })"><el-option v-for="x in ['GET', 'POST', 'PUT', 'DELETE']" :key="x" :value="x" /></el-select><el-input :model-value="d.url" placeholder="https://" class="mono" @update:model-value="(v: any) => set({ url: v })" /></div></el-form-item>
      <el-form-item :label="$t('请求头')"><Kv :model-value="d.headers" @update:model-value="(v: any) => set({ headers: v })" /></el-form-item>
      <el-form-item v-if="d.method !== 'GET'" :label="$t('请求内容')"><el-input :model-value="body(d.body)" type="textarea" :autosize="{ minRows: 3, maxRows: 12 }" class="mono" placeholder='{"device": "${code}", "temp": ${props.temp}}' @update:model-value="(v: any) => set({ body: v })" /><div class="hint">{{ $t('对方的回答在变量 http 里，后面可以用 ${vars.http.body}') }}</div></el-form-item>
    </template>
    <template v-else-if="type === 'mqtt'"><el-form-item :label="$t('主题')" required><el-input :model-value="d.topic" class="mono" @update:model-value="(v: any) => set({ topic: v })" /></el-form-item><el-form-item :label="$t('内容')"><el-input :model-value="body(d.body)" type="textarea" :autosize="{ minRows: 3, maxRows: 12 }" class="mono" @update:model-value="(v: any) => set({ body: v })" /></el-form-item></template>
    <el-form-item v-else-if="type === 'scene'" :label="$t('场景')" required><RefSelect :model-value="d.scene" entity="scene" @update:model-value="(v: any) => set({ scene: v || 0 })" /></el-form-item>
    <el-form-item v-else-if="type === 'log'" :label="$t('内容')"><el-input :model-value="d.text" type="textarea" @update:model-value="(v: any) => set({ text: v })" /></el-form-item>
    <p v-if="['notify', 'alert', 'http', 'mqtt', 'log', 'set', 'switch'].includes(type)" class="hint">{{ $t('可以用：') }}<code v-for="x in ['${name}', '${code}', '${props.temp}', '${vars.x}', '${alert.name}', '${now}']" :key="x">{{ x }}</code>{{ $t('；等号开头是公式：') }}<code>= temp * 1.8 + 32</code></p>
  </div>
</template>

<style scoped>
.nf { width: 100%; } .two { display: grid; grid-template-columns: 1fr 1fr; gap: 0 16px; } .hint code { display: inline-block; margin: 0 5px 0 0; line-height: 1.6; background: var(--panel-2); padding: 0 5px; border-radius: 4px; } .par { margin-bottom: 10px; } .par .row { padding-left: 24px; } .nf :deep(.el-form-item) { margin-bottom: 14px; }
</style>
