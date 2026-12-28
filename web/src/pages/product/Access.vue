<script setup lang="ts">
// Where and how a device of this product connects, with examples to copy, and who tried in vain.
import { CopyDocument, Refresh } from '@element-plus/icons-vue'
import { computed, ref } from 'vue'
import { get, type Row } from '../../lib/api'
import { ago, time } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { can, label } from '../../lib/store'
import { blank, tslOf } from '../../lib/tsl'
import { action, copy, show } from '../../lib/ui'

const p = defineProps<{ product: Row }>()
const a = ref<Row>(), lost = ref<Row[]>([]), how = ref('')
const load = async () => { try { a.value = await get(`/product/${p.product.id}/access`); lost.value = await get('/access/strangers', { product: p.product.key }); how.value ||= ['mqtt', 'http'].includes(p.product.transport) ? p.product.transport : 'channel' } catch (e) { show(e) } }
void load()
const sample = computed(() => JSON.stringify(Object.fromEntries(tslOf(p.product.tsl).properties.slice(0, 3).map((x) => [x.id, x.type === 'float' ? 21.5 : blank(x)]))))
const fill = (s: string) => s.replaceAll('{device}', 'DEVICE-CODE').replaceAll('{product}', p.product.key)
const tabs = computed(() => [a.value?.mqtt.enabled && ['mqtt', 'MQTT'], ['http', 'HTTP'], ['channel', t('通道')]].filter(Boolean) as [string, string][])
const examples = computed((): Record<string, string> => {
  const x = a.value
  if (!x) return {} as Record<string, string>
  const up = fill(x.mqtt.up).replace('{kind}', 'property'), down = fill(x.mqtt.down)
  return {
    mqtt: `# ${t('用 mosquitto 试一次')}\nmosquitto_pub -h ${x.host} -p ${x.mqtt.port} -i DEVICE-CODE \\\n  -u ${p.product.key}/DEVICE-CODE -P DEVICE-SECRET \\\n  -t ${up} -m '${sample.value}'\n\n# ${t('接收指令')}\nmosquitto_sub -h ${x.host} -p ${x.mqtt.port} -u ${p.product.key}/DEVICE-CODE -P DEVICE-SECRET -t '${down}'`,
    http: `curl -X POST ${fill(x.http).replace('{kind}', 'property')} \\\n  -H 'X-Device-Secret: DEVICE-SECRET' -H 'Content-Type: application/json' \\\n  -d '${sample.value}'`,
  }
})
const secret = ref('')
const [key] = action(async () => (secret.value = (await get(`/product/${p.product.id}/secret`)).secret))
const chans = computed(() => (a.value?.channels || []).filter((c: Row) => !c.productId || c.productId === p.product.id))
</script>

<template>
  <div v-if="a" class="cols">
    <section class="panel pad">
      <div class="row wrap" style="margin-bottom: 14px"><el-radio-group v-model="how"><el-radio-button v-for="[k, l] in tabs" :key="k" :value="k">{{ l }}</el-radio-button></el-radio-group></div>
      <div v-if="how === 'mqtt'" class="kv">
        <span>{{ $t('地址') }}</span><div><code>{{ a.host }}:{{ a.mqtt.port }}</code><template v-if="a.mqtt.tls">　TLS <code>{{ a.mqtt.tls }}</code></template><template v-if="a.mqtt.ws">　WebSocket <code>{{ a.mqtt.ws }}</code></template></div>
        <span>{{ $t('用户名') }}</span><code>{{ product.key }}/{{ $t('设备编号') }}</code>
        <span>{{ $t('密码') }}</span><div>{{ product.authMode === 'product' ? $t('产品密钥') : product.authMode === 'none' ? $t('不检查') : $t('设备密钥') }}</div>
        <span>{{ $t('上报主题') }}</span><code>{{ a.mqtt.up }}</code><span>{{ $t('订阅主题') }}</span><code>{{ a.mqtt.down }}</code>
        <span>kind</span><div class="small">property {{ $t('属性') }}　event {{ $t('事件') }}　reply {{ $t('回复指令') }}　info {{ $t('设备信息') }}　raw {{ $t('任意内容') }}</div></div>
      <div v-else-if="how === 'http'" class="kv"><span>{{ $t('地址') }}</span><code>{{ a.http }}</code><span>{{ $t('认证') }}</span><div>{{ $t('请求头 X-Device-Secret，或 Basic、Digest') }}</div><span>{{ $t('指令') }}</span><div>{{ $t('平台在回答里带上等待下发的指令') }}</div></div>
      <div v-else><p class="dim" style="margin-bottom: 10px">{{ $t('串口、TCP、UDP、Modbus 设备通过接入通道连接。') }}</p>
        <div v-if="!chans.length" class="empty">{{ $t('还没有通道') }}</div>
        <router-link v-for="c in chans" :key="c.id" :to="'/channels?id=' + c.id" class="chan"><b>{{ c.name }}</b><span>{{ label('channel_kind', c.kind) }}</span><code>{{ c.addr }}</code></router-link>
        <router-link v-if="can('channel:create')" to="/channels"><el-button size="small" style="margin-top: 10px">{{ $t('管理通道') }}</el-button></router-link></div>
      <template v-if="examples[how]"><div class="row" style="margin: 18px 0 6px"><h4 class="grow">{{ $t('示例') }}</h4><el-button size="small" :icon="CopyDocument" @click="copy(examples[how])">{{ $t('复制') }}</el-button></div><pre class="ex">{{ examples[how] }}</pre></template>
      <div v-if="product.authMode === 'product' && can('device:debug')" class="row" style="margin-top: 14px"><span class="dim">{{ $t('产品密钥') }}</span><button v-if="secret" class="link mono" @click="copy(secret)">{{ secret }}</button><el-button v-else size="small" @click="key">{{ $t('查看') }}</el-button></div>
    </section>
    <section class="panel pad">
      <div class="head"><h3 class="grow">{{ $t('没连上的设备') }}</h3><el-button :icon="Refresh" size="small" :title="$t('刷新')" @click="load" /></div>
      <p class="hint" style="margin: -8px 0 8px">{{ $t('服务启动以来被拒绝的连接。设备连不上时先看这里。') }}</p>
      <div v-if="!lost.length" class="empty">{{ $t('没有') }}</div>
      <div v-for="(x, i) in lost" :key="i" class="lost"><div class="row"><b class="mono cut grow">{{ x.device || $t('没报编号') }}</b><span class="dim small">{{ x.via.toUpperCase() }} {{ x.remote }}</span></div><p>{{ x.error }}</p><small class="dim" :title="time(x.at)">{{ ago(x.at) }}<template v-if="x.n > 1"> · {{ $t('共 {0} 次', x.n) }}</template></small></div>
    </section>
  </div>
</template>

<style scoped>
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 380px; gap: 14px; align-items: start; }
.kv { gap: 10px 18px; } .kv code { word-break: break-all; } h4 { font-size: 13.5px; }
.ex { background: var(--ink); color: #dbe6ea; border-radius: 8px; padding: 14px 16px; overflow: auto; white-space: pre; word-break: normal; }
.chan { display: grid; grid-template-columns: 1fr auto auto; gap: 14px; padding: 8px 0; border-top: 1px solid var(--line); color: var(--text); } .chan span { color: var(--dim); } .chan b { font-weight: 500; }
.lost { padding: 8px 0; border-top: 1px solid var(--line); } .lost p { font-size: 13px; margin: 2px 0; }
@media (max-width: 1100px) { .cols { grid-template-columns: minmax(0, 1fr); } }
</style>
