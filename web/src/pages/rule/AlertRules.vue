<script setup lang="ts">
import { reactive } from 'vue'
import Conds from '../../comp/Conds.vue'
import EntityPage from '../../comp/EntityPage.vue'
import RefSelect from '../../comp/RefSelect.vue'
import Tone from '../../comp/Tone.vue'
import { put, type Row } from '../../lib/api'
import { t } from '../../lib/i18n'
import { groupText, productModel } from '../../lib/rules'
import { can, opts } from '../../lib/store'
import { show } from '../../lib/ui'

const more = reactive({ notify: true })
const what = (r: Row) => { const m = productModel(r.productId), x = r.trigger || {}; return x.type === 'offline' ? t('设备离线') : x.type === 'silent' ? t('很久没有数据') : x.type === 'event' ? t('事件：{0}', m.events.find((e) => e.id === x.event)?.name || x.event) + (x.items?.length ? '，' + groupText(x, m) : '') : groupText(x, m) }
const check = (m: Row) => { const x = m.trigger || {}; if (x.type === 'event' ? !x.event : (x.type || 'prop') === 'prop' && !x.items?.length) return t('请填写触发条件'); if (x.type === 'silent' && !m.forS) return t('请填写多久没有数据算异常') }
const opened = (m: Row) => { m.deviceUsers ||= []; m.trigger ||= { type: 'prop', match: 'all', items: [{ type: 'prop', op: '>' }] }; more.notify = true }
async function turn(r: Row, on: boolean) { try { await put('/e/alert_rule/' + r.id, { enabled: on }); r.enabled = on } catch (e) { show(e) } }
const steps: [number, string][] = [[0, '马上'], [30, '30 秒'], [60, '1 分钟'], [300, '5 分钟'], [600, '10 分钟'], [1800, '30 分钟'], [3600, '1 小时'], [14400, '4 小时'], [86400, '1 天']]
</script>

<template>
  <EntityPage entity="alert_rule" :cols="['name', 'level', 'productId', 'trigger', 'enabled']" :form-width="760" :check="check" @form-opened="opened">
    <template #c-trigger="{ row }"><span class="small">{{ what(row) }}</span></template><template #c-level="{ row }"><Tone of="alert_level" :v="row.level" /></template>
    <template #c-enabled="{ row }"><el-switch :model-value="row.enabled" :disabled="!can('alert_rule:update')" size="small" @change="(v: any) => turn(row, v)" /></template>
    <template #f-level="{ model, field }"><el-form-item :label="field.label" required class="wide"><el-radio-group v-model="model.level"><el-radio-button v-for="o in opts('alert_level')" :key="o.value" :value="o.value">{{ o.label }}</el-radio-button></el-radio-group></el-form-item></template>
    <template #f-devices="{ model, field }"><el-form-item :label="field.label"><RefSelect v-model="model.devices" entity="device" multiple :filter="{ productId: model.productId }" :placeholder="$t('产品下的全部设备')" /></el-form-item></template>
    <template #f-trigger="{ model }"><el-form-item :label="$t('触发条件')" required class="wide"><template v-if="model.trigger"><el-radio-group :model-value="model.trigger.type || 'prop'" style="margin-bottom: 10px" @change="(v: any) => (model.trigger = { type: v, match: 'all', items: v === 'prop' ? [{ type: 'prop', op: '>' }] : [] })"><el-radio-button value="prop">{{ $t('数据异常') }}</el-radio-button><el-radio-button value="event">{{ $t('发生事件') }}</el-radio-button><el-radio-button value="offline">{{ $t('设备离线') }}</el-radio-button><el-radio-button value="silent">{{ $t('没有数据') }}</el-radio-button></el-radio-group>
      <el-select v-if="model.trigger.type === 'event'" v-model="model.trigger.event" filterable allow-create :placeholder="$t('选事件')" style="margin-bottom: 10px"><el-option v-for="e in productModel(model.productId).events" :key="e.id" :value="e.id" :label="e.name" /></el-select>
      <Conds v-if="!model.trigger.type || model.trigger.type === 'prop' || model.trigger.type === 'event'" :model-value="model.trigger" :product="model.productId" :types="model.trigger.type === 'event' ? ['event', 'prop', 'time', 'expr'] : ['prop', 'time', 'expr']" :event="model.trigger.event" :others="false" @update:model-value="(v: any) => (model.trigger = { ...model.trigger, ...v })" /></template></el-form-item></template>
    <template #f-forS="{ model }"><el-form-item v-if="model.trigger?.type !== 'event'" class="wide" :label="model.trigger?.type === 'silent' ? $t('多久没有数据算异常') : $t('持续多久才告警')"><el-select v-model="model.forS" filterable allow-create style="width: 200px" @change="(v: any) => (model.forS = +v || 0)"><el-option v-for="[n, l] in steps" v-show="n || model.trigger?.type !== 'silent'" :key="n" :value="n" :label="$t(l)" /></el-select></el-form-item></template>
    <template #f-recover="{ model }"><el-form-item v-if="(model.trigger?.type || 'prop') === 'prop'" class="wide" :label="$t('恢复条件')"><el-checkbox :model-value="!!model.recover?.items?.length" @change="(v: any) => (model.recover = v ? { match: 'all', items: [{ ...(model.trigger?.items?.[0] || { type: 'prop' }), op: '<' }] } : null)">{{ $t('另外设置（不勾：数据回到正常就算恢复）') }}</el-checkbox><Conds v-if="model.recover?.items?.length" v-model="model.recover" :product="model.productId" :types="['prop', 'time', 'expr']" :others="false" /></el-form-item></template>
    <template #f-notify="{ model, field }"><el-divider class="wide" content-position="left">{{ $t('通知谁') }}</el-divider><el-form-item :label="field.label" class="wide"><RefSelect v-model="model.notify" entity="notify_template" multiple :placeholder="$t('不选：只发站内消息')" /></el-form-item></template>
    <template #f-deviceUsers="{ model, field }">
      <el-form-item :label="field.label" class="wide">
        <div style="width: 100%">
          <div class="dim small">{{ $t('指定设备使用此处的通知人，其他设备沿用规则设置。升级通知人单独设置。') }}</div>
          <div v-for="(route, i) in model.deviceUsers" :key="i" class="recipients">
            <RefSelect v-model="route.deviceId" entity="device" :filter="{ productId: model.productId }" :placeholder="$t('选择设备')" />
            <RefSelect v-model="route.users" entity="user" multiple :placeholder="$t('选择通知人')" />
            <button type="button" class="link" @click="model.deviceUsers.splice(i, 1)">{{ $t('移除') }}</button>
          </div>
          <button type="button" class="link" :disabled="!model.productId" @click="model.deviceUsers.push({ users: [] })">{{ $t('添加设备通知人') }}</button>
        </div>
      </el-form-item>
    </template>
    <template #f-openLimit="{ model, field }">
      <el-form-item v-if="model.repeatS" class="wide" :label="field.label">
        <el-input-number v-model="model.openLimit" :min="0" :max="1000000" :precision="0" />
        <span class="small dim">{{ $t('本规则未处理数达到阈值时暂停重复提醒，减少后恢复。填 0 不限。') }}</span>
      </el-form-item>
    </template>
    <template #f-repeatLimit="{ model, field }"><el-form-item v-if="model.repeatS" class="wide" :label="field.label"><el-input-number v-model="model.repeatLimit" :min="0" :max="10000" :precision="0" /><span class="small dim">{{ $t('0 表示不限次数，不含首次、恢复和升级通知') }}</span></el-form-item></template>
    <template #f-repeatS="{ model }"><el-form-item :label="$t('一直没处理，隔多久再通知')"><el-select v-model="model.repeatS" filterable allow-create @change="(v: any) => (model.repeatS = +v || 0)"><el-option :value="0" :label="$t('只通知一次')" /><el-option v-for="[n, l] in steps.slice(3)" :key="n" :value="n" :label="$t(l)" /></el-select></el-form-item></template>
    <template #f-upgradeS="{ model }"><el-form-item :label="$t('多久没处理就通知上级')"><el-select v-model="model.upgradeS" filterable allow-create @change="(v: any) => (model.upgradeS = +v || 0)"><el-option :value="0" :label="$t('不升级')" /><el-option v-for="[n, l] in steps.slice(3)" :key="n" :value="n" :label="$t(l)" /></el-select></el-form-item></template>
    <template #f-upUsers="{ model, field }"><el-form-item v-if="model.upgradeS" :label="field.label" class="wide"><RefSelect v-model="model.upUsers" entity="user" multiple /></el-form-item></template>
  </EntityPage>
</template>
<style scoped>
.recipients { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr) auto; gap: 8px; margin: 6px 0 }
@media (max-width: 620px) { .recipients { grid-template-columns: minmax(0, 1fr); border-bottom: 1px solid var(--el-border-color); padding-bottom: 8px } }
</style>
