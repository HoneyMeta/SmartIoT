<script setup lang="ts">
import { ref, watch } from 'vue'
import CommandForm from '../../comp/CommandForm.vue'
import ConfigForm from '../../comp/ConfigForm.vue'
import EntityPage from '../../comp/EntityPage.vue'
import { post, type Row } from '../../lib/api'
import { ago, time } from '../../lib/fmt'
import { jobForms } from '../../lib/forms'
import { t } from '../../lib/i18n'
import { can, opts } from '../../lib/store'
import { action, ok } from '../../lib/ui'

const page = ref<InstanceType<typeof EntityPage>>(), form = ref<any>(), model = ref<Row>()
watch(() => model.value?.kind, (n, o) => { if (model.value && !model.value.id && o && n !== o) model.value.params = null })
const check = () => { const x = form.value?.missing(); if (x) return t('请填写{0}', t(x)) }
const [now] = action(async (r: Row) => { try { const x = await post(`/job/${r.id}/run`); ok(x.message || t('执行完了')) } finally { void page.value!.reload() } })
</script>

<template>
  <EntityPage ref="page" entity="job" :cols="['name', 'kind', 'cron', 'enabled', 'lastAt', 'lastMsg']" :check="check" :action-width="190" @form-opened="(m) => (model = m)">
    <template #c-lastAt="{ row }"><span v-if="row.lastAt" :title="time(row.lastAt)">{{ ago(row.lastAt) }}</span><span v-else class="dim">–</span></template><template #c-lastMsg="{ row }"><span :style="row.lastAt && !row.lastOk ? 'color: var(--bad)' : ''">{{ row.lastMsg }}</span></template>
    <template #actions="{ row }"><button v-if="can('job:update')" class="link" @click="now(row)">{{ $t('马上执行') }}</button></template>
    <template #f-kind="{ model: m, field, id }"><el-form-item :label="field.label" required class="wide"><el-select v-model="m.kind" :disabled="!!id"><el-option v-for="o in opts('job_kind')" :key="o.value" :value="o.value" :label="o.label" /></el-select></el-form-item></template>
    <template #f-params="{ model: m }"><CommandForm v-if="m.kind === 'command'" ref="form" v-model="m.params" /><ConfigForm v-else-if="jobForms[m.kind]?.length" ref="form" :key="m.kind" v-model="m.params" :items="jobForms[m.kind]" /></template>
  </EntityPage>
</template>
