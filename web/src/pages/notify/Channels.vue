<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import ConfigForm from '../../comp/ConfigForm.vue'
import EntityPage from '../../comp/EntityPage.vue'
import { type Row } from '../../lib/api'
import { notifyForms } from '../../lib/forms'
import { t } from '../../lib/i18n'
import { can, opts } from '../../lib/store'

const form = ref<InstanceType<typeof ConfigForm>>(), model = ref<Row>(), router = useRouter()
watch(() => model.value?.kind, (n, o) => { if (model.value && !model.value.id && o && n !== o) model.value.config = {} })
const check = () => { const x = form.value?.missing(); if (x) return t('请填写{0}', t(x)) }
const hints: Record<string, string> = {
  inbox: '发到平台右上角的消息里。不用填账号。', dingtalk: '在钉钉群里加“自定义机器人”，把它的 Webhook 地址填在这里。', wecom: '在企业微信群里加“群机器人”，把它的 Webhook 地址填在这里。', feishu: '在飞书群里加“自定义机器人”，把它的 Webhook 地址填在这里。',
  webhook: '把告警以 JSON 推送到自己的系统。', mqtt: '发到平台自己的 MQTT 服务，由您的程序订阅。',
}
</script>

<template>
  <EntityPage entity="notify_channel" :check="check" :action-width="190" @form-opened="(m) => (model = m)">
    <template #before><p class="lead">{{ $t('渠道是发送账号。填好渠道后，再到“通知模板”里写内容，告警规则和场景选用模板。') }}</p></template>
    <template #actions="{ row }"><button v-if="can('notify_template:read')" class="link" @click="router.push('/notify-templates?channelId=' + row.id)">{{ $t('模板') }}</button></template>
    <template #f-kind="{ model: m, field, id }"><el-form-item :label="field.label" required class="wide"><el-select v-model="m.kind" filterable :disabled="!!id"><el-option v-for="o in opts('notify_kind')" :key="o.value" :value="o.value" :label="o.label" /></el-select><div v-if="hints[m.kind]" class="hint">{{ $t(hints[m.kind]) }}</div></el-form-item></template>
    <template #f-config="{ model: m }"><ConfigForm v-if="m.kind" ref="form" :key="m.kind" v-model="m.config" :items="notifyForms[m.kind] || []" /></template>
  </EntityPage>
</template>
