<script setup lang="ts">
import { Collection, Document, Files, Share } from '@element-plus/icons-vue'
import { computed, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import CommandDialog from '../../comp/CommandDialog.vue'
import DeviceConf from '../../comp/DeviceConf.vue'
import EntityPage from '../../comp/EntityPage.vue'
import RefSelect from '../../comp/RefSelect.vue'
import Tone from '../../comp/Tone.vue'
import { get, post, saveBlob, send, type Row } from '../../lib/api'
import { ago, time } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { live } from '../../lib/live'
import { can } from '../../lib/store'
import { action, bad, ok } from '../../lib/ui'

const router = useRouter()
const list = ref<InstanceType<typeof EntityPage>>(), rows = ref<Row[]>([])
const ids = computed(() => rows.value.map((r) => r.id as number))
live({
  devices: ids,
  on: (m) => {
    const r = rows.value.find((x) => x.id === m.device)
    if (!r) return
    if (m.kind === 'state') r.state = m.data.state
    if (m.kind === 'props' || m.kind === 'state') r.lastSeen = new Date(m.at).toISOString()
  },
  back: () => list.value?.reload(),
})

const batch = reactive({ show: false, action: 'group', value: undefined as number | undefined })
const picked = computed(() => (list.value?.picked || []) as Row[])
const [run, running] = action(async () => {
  const sel = picked.value.map((r) => r.id)
  const r = await post('/device/batch', { ids: sel, action: batch.action, value: batch.value || 0 })
  ok(t('已处理 {0} 台', r.done))
  batch.show = false
  void list.value!.reload()
})

const gen = reactive({ show: false, productId: undefined as number | undefined, count: 10, prefix: '', start: 1, digits: 4, name: '', groupId: undefined as number | undefined, random: false })
const [generate, generating] = action(async () => {
  if (!gen.productId) return bad(t('请选择产品'))
  const r = await send('POST', '/device/generate', { ...gen, digits: gen.random ? 0 : gen.digits, groupId: gen.groupId || 0 })
  saveBlob(await r.blob(), 'devices.xlsx')
  gen.show = false
  ok(t('已生成 {0} 台，编号和密钥在下载的表格里', gen.count))
  void list.value!.reload()
})

// Commands for many devices need one product, because the thing model says what can be sent.
const cmd = ref<InstanceType<typeof CommandDialog>>(), menu = ref<{ props: any[]; services: any[] }>({ props: [], services: [] })
async function functions() {
  const p = new Set(picked.value.map((r) => r.productId))
  if (p.size !== 1) return bad(t('批量下发要选同一个产品的设备'))
  const r = await get('/e/product/' + [...p][0])
  menu.value = { props: (r.row.tsl?.properties || []).filter((x: Row) => x.write), services: r.row.tsl?.services || [] }
  if (!menu.value.props.length && !menu.value.services.length) bad(t('这个产品没有可以下发的内容'))
}
function done(id: number, _: Row, created: boolean) {
  if (created) void router.push('/device/' + id + '?new=1')
}
</script>

<template>
  <EntityPage ref="list" entity="device" :cols="['name', 'code', 'productId', 'groupId', 'state', 'lastSeen', 'firmware']" :filters="['productId', 'groupId', 'state']"
    :form-hide="['config']" :action-width="150" @open="(r) => router.push('/device/' + r.id)" @loaded="(l) => (rows = l)" @saved="done">
    <template #c-state="{ row }"><Tone of="device_state" :v="row.state" /></template>
    <template #c-lastSeen="{ row }"><span :title="time(row.lastSeen)">{{ ago(row.lastSeen) }}</span></template>
    <template #tools><el-button v-if="can('device:create')" :icon="Files" @click="gen.show = true">{{ $t('批量生成') }}</el-button></template>
    <template #batch>
      <template v-if="picked.length">
        <el-popover v-if="can('device:control')" trigger="click" :width="260" @before-enter="functions">
          <template #reference><el-button :icon="Share">{{ $t('批量下发') }}</el-button></template>
          <div class="fn"><button v-for="x in menu.props" :key="x.id" class="link" @click="cmd!.open({ prop: x })">{{ $t('设置{0}', x.name) }}</button><button v-for="x in menu.services" :key="x.id" class="link" @click="cmd!.open({ service: x })">{{ x.name }}</button></div>
        </el-popover>
        <el-button v-if="can('device:update')" :icon="Collection" @click="((batch.action = 'group'), (batch.value = undefined), (batch.show = true))">{{ $t('批量操作') }}</el-button>
      </template>
    </template>
    <template #actions="{ row }"><router-link :to="'/device/' + row.id">{{ $t('详情') }}</router-link></template>
    <template #f-gatewayId="{ model, field }"><el-form-item :label="field.label"><RefSelect v-model="model.gatewayId" entity="device" :filter="{ gatewayId: 0 }" /><div class="hint">{{ $t('子设备填写。没有网关的留空。') }}</div></el-form-item></template>
    <template #bottom="{ model }"><DeviceConf :model="model" /></template>
  </EntityPage>

  <el-dialog v-model="batch.show" :title="$t('批量操作 {0} 台设备', picked.length)" width="440">
    <el-form label-position="top">
      <el-form-item :label="$t('操作')"><el-select v-model="batch.action" @change="batch.value = undefined">
        <el-option value="group" :label="$t('换分组')" /><el-option value="dept" :label="$t('换部门')" /><el-option value="gateway" :label="$t('换网关')" /><el-option value="enable" :label="$t('启用')" /><el-option value="disable" :label="$t('禁用')" />
      </el-select></el-form-item>
      <el-form-item v-if="batch.action === 'group'" :label="$t('分组')"><RefSelect v-model="batch.value" entity="device_group" /></el-form-item>
      <el-form-item v-if="batch.action === 'dept'" :label="$t('部门')"><RefSelect v-model="batch.value" entity="dept" /></el-form-item>
      <el-form-item v-if="batch.action === 'gateway'" :label="$t('网关')"><RefSelect v-model="batch.value" entity="device" :filter="{ gatewayId: 0 }" /></el-form-item>
      <p v-if="['group', 'dept', 'gateway'].includes(batch.action)" class="hint">{{ $t('留空表示取消。') }}</p>
    </el-form>
    <template #footer><el-button @click="batch.show = false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="running" @click="run">{{ $t('确定') }}</el-button></template>
  </el-dialog>

  <el-dialog v-model="gen.show" :title="$t('批量生成设备')" width="520">
    <p class="dim" style="margin-bottom: 14px"><el-icon><Document /></el-icon> {{ $t('一次生成一批编号和密钥，下载成表格给生产线烧录。') }}</p>
    <el-form label-position="top">
      <el-form-item :label="$t('产品')" required><RefSelect v-model="gen.productId" entity="product" /></el-form-item>
      <div class="two">
        <el-form-item :label="$t('数量')"><el-input-number v-model="gen.count" :min="1" :max="10000" controls-position="right" /></el-form-item>
        <el-form-item :label="$t('分组')"><RefSelect v-model="gen.groupId" entity="device_group" /></el-form-item>
        <el-form-item :label="$t('编号前缀')"><el-input v-model="gen.prefix" placeholder="TH-" /></el-form-item>
        <el-form-item :label="$t('名称')"><el-input v-model="gen.name" :placeholder="$t('留空用产品名称')" /></el-form-item>
      </div>
      <el-form-item :label="$t('编号')"><el-radio-group v-model="gen.random"><el-radio :value="false">{{ $t('顺序号') }}</el-radio><el-radio :value="true">{{ $t('随机') }}</el-radio></el-radio-group></el-form-item>
      <div v-if="!gen.random" class="two">
        <el-form-item :label="$t('起始号')"><el-input-number v-model="gen.start" :min="0" controls-position="right" /></el-form-item>
        <el-form-item :label="$t('位数')"><el-input-number v-model="gen.digits" :min="1" :max="20" controls-position="right" /></el-form-item>
      </div>
      <p v-if="!gen.random" class="hint">{{ $t('例如') }} <code>{{ gen.prefix + String(gen.start).padStart(gen.digits, '0') }}</code></p>
    </el-form>
    <template #footer><el-button @click="gen.show = false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="generating" @click="generate">{{ $t('生成并下载') }}</el-button></template>
  </el-dialog>
  <CommandDialog ref="cmd" :devices="picked.map((r) => r.id)" />
</template>

<style scoped>
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 0 18px; }
.fn { display: grid; gap: 8px; max-height: 300px; overflow: auto; }
</style>
