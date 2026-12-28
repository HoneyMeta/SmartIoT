<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import EntityPage from '../../comp/EntityPage.vue'
import RefSelect from '../../comp/RefSelect.vue'
import { get, post, type Row } from '../../lib/api'
import { t } from '../../lib/i18n'
import { can } from '../../lib/store'
import { action, ok } from '../../lib/ui'

const kinds = ref<Record<number, string>>({}), model = ref<Row>()
get('/e/notify_channel', { size: 1000 }).then((r) => (kinds.value = Object.fromEntries(r.rows.map((x: Row) => [x.id, x.kind])))).catch(() => 0)
const kind = computed(() => kinds.value[model.value?.channelId] || '')
const robot = computed(() => kind.value !== 'email')
const vars: Record<string, string> = { device: '设备名称', code: '设备编号', product: '产品名称', alert: '告警名称', level: '告警级别', detail: '详细内容', time: '发生时间', status: '状态', address: '安装地址', count: '次数' }
const area = ref<any>()
function put(k: string) {
  const s = '${' + k + '}', m = model.value!
  const el = area.value?.textarea as HTMLTextAreaElement | undefined, i = el?.selectionStart ?? m.content.length
  m.content = m.content.slice(0, i) + s + m.content.slice(i)
}
const sample: Record<string, string> = { device: t('1 号水泵'), code: 'PUMP-01', product: t('水泵控制器'), alert: t('温度过高'), level: t('严重'), detail: t('温度 86 °C，超过 80 °C'), time: '2026-01-01 08:30:00', status: t('未处理'), address: t('一号车间'), count: '1', title: t('测试'), minutes: '5' }
const fill = (s?: string) => (s || '').replace(/\$\{\s*([\w.]+)\s*\}/g, (_, k) => sample[k] ?? (k.startsWith('props.') ? '86' : ''))
const to = reactive({ show: false, id: 0, name: '', to: '', ask: false })
const [send, busy] = action(async () => { await post('/notify/test', { templateId: to.id, to: to.to.trim() }); to.show = false; ok(t('已经发出，请查收')) })
const test = (r: Row) => { Object.assign(to, { show: true, id: r.id, name: r.name, to: '', ask: kinds.value[r.channelId] === 'email' }) }
const eg = { title: '${level}：${alert}', content: '${device}：${detail}', props: '${props.temp}', name: '${device}' }
</script>

<template>
  <EntityPage entity="notify_template" :form-width="720" :action-width="190" @form-opened="(m) => (model = m)">
    <template #actions="{ row }"><button v-if="can('notify_template:update')" class="link" @click="test(row)">{{ $t('发一条试试') }}</button></template>
    <template #f-channelId="{ model: m, field }"><el-form-item :label="field.label" required><RefSelect v-model="m.channelId" entity="notify_channel" /></el-form-item></template>
    <template #f-title="{ model: m, field }"><el-form-item :label="field.label" class="wide"><el-input v-model="m.title" :placeholder="eg.title" /></el-form-item></template>
    <template #f-content="{ model: m, field }"><el-form-item class="wide" :label="field.label"><div class="vars"><button v-for="(l, k) in vars" :key="k" type="button" @click="put(String(k))">{{ $t(l) }}</button></div><el-input ref="area" v-model="m.content" type="textarea" :autosize="{ minRows: 4, maxRows: 12 }" :placeholder="eg.content" /><div class="hint">{{ $t('设备的数据写成 {0}，点号后面是属性标识。', eg.props) }}</div><div v-if="m.content || m.title" class="view"><small>{{ $t('发出去的样子') }}</small><b v-if="m.title">{{ fill(m.title) }}</b><p>{{ fill(m.content) }}</p></div></el-form-item></template>
    <template #f-extra="{ model: m }"><el-form-item v-if="!robot" :label="$t('另外发给')" class="wide"><el-input v-model="m.extra" placeholder="a@example.com, b@example.com" /><div class="hint">{{ $t('除了规则里选的通知人，每次都发给这些人。多个用逗号隔开。') }}</div></el-form-item></template>
  </EntityPage>
  <el-dialog v-model="to.show" :title="$t('发一条试试')" width="440"><p class="dim" style="margin-bottom: 12px">{{ $t('用样例数据发一条“{0}”。', to.name) }}{{ to.ask ? $t('不填就发给自己。') : $t('发给自己。') }}</p><el-input v-if="to.ask" v-model="to.to" :placeholder="$t('邮箱')" @keyup.enter="send" /><template #footer><el-button @click="to.show = false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="busy" @click="send">{{ $t('发送') }}</el-button></template></el-dialog>
</template>

<style scoped>
.vars { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 8px; width: 100%; } .vars button { font: inherit; font-size: 12.5px; line-height: 1.5; padding: 2px 10px; border-radius: 20px; border: 1px solid var(--line); background: var(--panel-2); color: var(--text); cursor: pointer; } .vars button:hover { border-color: var(--el-color-primary); color: var(--el-color-primary); }
.view { width: 100%; margin-top: 10px; background: var(--panel-2); border-left: 3px solid var(--honey); border-radius: 0 7px 7px 0; padding: 8px 14px 10px; line-height: 1.6; } .view small { color: var(--dim); } .view b { display: block; font-weight: 600; } .view p { white-space: pre-wrap; }
</style>
