<script setup lang="ts">
// Decode scripts of a product, with a try-out next to the editor: paste a packet, see what the platform makes of it.
import { Plus, VideoPlay } from '@element-plus/icons-vue'
import { computed, reactive, ref, watch } from 'vue'
import Code from '../../comp/Code.vue'
import Tone from '../../comp/Tone.vue'
import { del, get, post, put, type Row } from '../../lib/api'
import { pretty } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { tslOf } from '../../lib/tsl'
import { action, ask, ok, show, sure } from '../../lib/ui'

const p = defineProps<{ product: Row; readonly?: boolean }>()
const list = ref<Row[]>([]), cur = ref<Row>(), code = ref('')
const starter = `// ${t('b 是收到的字节数组。返回 null 表示不是我们的报文。')}
function decode(b, ctx) {
  if (b.length < 5) return null;
  return {
    props: { temp: i16(b, 0) / 10 },   // ${t('属性标识和物模型一致')}
    // event: "fault", data: { code: b[2] },
    // register: "DEV-001",            // ${t('注册包：返回设备编号')}
    // answer: [0x06],                 // ${t('要回给设备的字节')}
  };
}

// ${t('把平台的指令变成字节。cmd.kind 是 property 或 service，cmd.params 是参数。')}
function encode(cmd, ctx) {
  throw new Error("${t('不支持这个指令')}");
}
`
async function load(id?: number) {
  try {
    list.value = (await get('/e/script', { 'f.productId': p.product.id, size: 100, sort: 'id' })).rows
    choose(list.value.find((x) => x.id === id) || list.value.find((x) => x.active) || list.value[0])
  } catch (e) { show(e) }
}
function choose(x?: Row) { cur.value = x; code.value = x?.code || '' }
watch(() => p.product.id, () => load(), { immediate: true })
const dirty = computed(() => !!cur.value && code.value !== cur.value.code)

const [add] = action(async () => {
  const name = await ask(t('脚本名称'), t('报文解析'), { required: true })
  if (name === null) return
  const r = await post('/e/script', { productId: p.product.id, name, kind: 'codec', code: starter, active: !list.value.length })
  await load(r.id)
})
const [save, busy] = action(async () => { await put('/e/script/' + cur.value!.id, { code: code.value }); ok(cur.value!.active ? t('已保存，马上生效') : t('已保存')); await load(cur.value!.id) })
const [use] = action(async () => { await put('/e/script/' + cur.value!.id, { code: code.value, active: true }); ok(t('已启用')); await load(cur.value!.id) })
const [stop] = action(async () => { await put('/e/script/' + cur.value!.id, { active: false }); ok(t('已停用')); await load(cur.value!.id) })
const [remove] = action(async () => { if (await sure(t('确定删除“{0}”吗？删除后不能恢复。', cur.value!.name), t('删除'))) { await del('/e/script/' + cur.value!.id); await load() } })

const tr = reactive({ fn: 'decode', data: '', hex: true, kind: 'property', ident: '', params: {} as any }), out = ref<Row>()
const tsl = computed(() => tslOf(p.product.tsl))
const [run, running] = action(async () => {
  out.value = await post('/script/try', tr.fn === 'decode' ? { code: code.value, fn: 'decode', data: tr.data, hex: tr.hex, device: 'TEST' } : { code: code.value, fn: 'encode', device: 'TEST', cmd: { no: '1', kind: tr.kind, ident: tr.ident, params: tr.params } })
})
const known = (k: string) => tsl.value.properties.some((x) => x.id === k)
const strange = computed(() => (out.value?.messages || []).flatMap((m: Row) => Object.keys(m.props || {})).filter((k: string) => !known(k)))
const spaced = (s: string) => (s || '').replace(/(..)(?=.)/g, '$1 ')
defineExpose({ dirty })
</script>

<template>
  <div v-if="!list.length" class="panel empty">
    <p style="margin-bottom: 14px">{{ $t('设备用自己的报文格式时，写一段 JavaScript 把报文变成属性和事件。') }}</p>
    <template v-if="!readonly"><el-button type="primary" :icon="Plus" @click="add">{{ $t('写解析脚本') }}</el-button></template>
  </div>
  <div v-else class="cols">
    <section class="panel">
      <div class="row wrap pad" style="padding-bottom: 12px"><el-select :model-value="cur?.id" style="width: 200px" @change="(id: number) => choose(list.find((x) => x.id === id))"><el-option v-for="x in list" :key="x.id" :value="x.id" :label="x.name" /></el-select>
        <Tone v-if="cur" :v="cur.active ? 'running' : 'stopped'" :text="cur.active ? $t('生效中') : $t('没启用')" /><Tone v-if="dirty" v="warn" :text="$t('有改动没保存')" /><span class="grow" />
        <template v-if="!readonly && cur"><el-button :icon="Plus" :title="$t('新脚本')" @click="add" /><el-button v-if="!cur.active" @click="remove">{{ $t('删除') }}</el-button><el-button v-if="cur.active" @click="stop">{{ $t('停用') }}</el-button><el-button v-else @click="use">{{ $t('保存并启用') }}</el-button><el-button type="primary" :disabled="!dirty" :loading="busy" @click="save">{{ $t('保存') }}</el-button></template></div>
      <Code v-model="code" lang="js" height="560px" :readonly="readonly" />
    </section>
    <section class="panel pad">
      <div class="head"><h3 class="grow">{{ $t('试一试') }}</h3><el-radio-group v-model="tr.fn" size="small" @change="out = undefined"><el-radio-button value="decode">{{ $t('解析上报') }}</el-radio-button><el-radio-button value="encode">{{ $t('生成指令') }}</el-radio-button></el-radio-group></div>
      <template v-if="tr.fn === 'decode'"><el-input v-model="tr.data" type="textarea" :autosize="{ minRows: 3, maxRows: 9 }" class="mono" :placeholder="$t('粘贴一包设备发来的数据，例如 AA 55 05 01 00 D7 02 26 01 04')" /><el-checkbox v-model="tr.hex" style="margin-top: 6px">{{ $t('十六进制') }}</el-checkbox></template>
      <template v-else>
        <el-radio-group v-model="tr.kind" size="small" style="margin-bottom: 10px"><el-radio-button value="property">{{ $t('设置属性') }}</el-radio-button><el-radio-button value="service">{{ $t('调用功能') }}</el-radio-button></el-radio-group>
        <el-select v-if="tr.kind === 'service'" v-model="tr.ident" style="margin-bottom: 10px"><el-option v-for="x in tsl.services" :key="x.id" :value="x.id" :label="x.name" /></el-select>
        <Code v-model="tr.params" json height="110px" /><p class="hint">{{ $t('参数，例如') }} <code>{"sw": true}</code></p></template>
      <el-button type="primary" plain :icon="VideoPlay" :loading="running" style="display: flex; margin: 10px 0 14px" @click="run">{{ $t('运行') }}</el-button>
      <template v-if="out">
        <el-alert v-if="out.error" type="error" :closable="false" :title="out.error" />
        <template v-else-if="tr.fn === 'encode'"><h4>{{ $t('发给设备的字节') }}</h4><pre class="res">{{ spaced(out.hex) || $t('没有内容') }}</pre></template>
        <template v-else>
          <p v-if="!out.messages?.length && !out.register" class="dim">{{ $t('脚本返回了 null：这一包不算有效数据。') }}</p>
          <template v-if="out.register"><h4>{{ $t('识别出设备') }}</h4><pre class="res">{{ out.register }}</pre></template>
          <template v-if="out.messages?.length"><h4>{{ $t('得到的数据') }}</h4><pre class="res">{{ pretty(out.messages) }}</pre></template>
          <p v-if="strange.length" class="hint" style="color: var(--warn)">{{ $t('物模型里没有这些标识，会被忽略：{0}', strange.join('、')) }}</p>
          <template v-if="out.reply"><h4>{{ $t('回给设备') }}</h4><pre class="res">{{ spaced(out.reply) }}</pre></template></template>
        <template v-if="out.logs?.length"><h4>{{ $t('脚本里打印的内容') }}</h4><pre class="res">{{ out.logs.join('\n') }}</pre></template>
      </template>
      <h4>{{ $t('可以用的函数') }}</h4>
      <p class="hint mono">u8 i8 u16 i16 u32 i32 f32 f64(b, {{ $t('位置') }})<br />u16le i16le u32le i32le f32le(b, {{ $t('位置') }})<br />bcd(b, {{ $t('位置') }}, {{ $t('字节数') }}) · bit(n, {{ $t('第几位') }})<br />p16 p32 pf32 p16le p32le(n) · concat(a, b)<br />hex toHex text bytes base64 unbase64 xml<br />crc16 crc16ccitt sum8 xor8(b) · log()</p>
    </section>
  </div>
</template>

<style scoped>
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 400px; gap: 14px; align-items: start; }
h4 { font-size: 13px; margin: 14px 0 5px; } .res { background: var(--panel-2); border-radius: 7px; padding: 10px 12px; max-height: 260px; overflow: auto; }
@media (max-width: 1100px) { .cols { grid-template-columns: minmax(0, 1fr); } }
</style>
