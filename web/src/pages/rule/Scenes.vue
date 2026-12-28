<script setup lang="ts">
import { ArrowDown } from '@element-plus/icons-vue'
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import EntityPage from '../../comp/EntityPage.vue'
import { get, post, put, type Row } from '../../lib/api'
import { t } from '../../lib/i18n'
import { brief } from '../../lib/rules'
import { can } from '../../lib/store'
import { action, ok, show } from '../../lib/ui'

const router = useRouter(), page = ref<InstanceType<typeof EntityPage>>()
const [run] = action(async (r: Row) => { await post(`/scene/${r.id}/run`); ok(t('已开始执行“{0}”', r.name)); setTimeout(() => page.value?.reload(), 1500) })
async function turn(r: Row, on: boolean) { try { await put('/e/scene/' + r.id, { enabled: on }); r.enabled = on } catch (e) { show(e) } }
const [copyOf] = action(async (r: Row) => { const x = (await get('/e/scene/' + r.id)).row; const y = await post('/e/scene', { name: x.name + ' ' + t('副本'), mode: x.mode, triggers: x.triggers, conds: x.conds, actions: x.actions, graph: x.graph, silentS: x.silentS, enabled: false, remark: x.remark }); void router.push('/scene/' + y.id) })
const when = (r: Row) => (r.mode === 'flow' ? (r.graph?.nodes || []).filter((n: Row) => n.type.startsWith('trigger.')).map((n: Row) => brief(n.type, n.data)) : (r.triggers || []).map((x: Row) => brief('trigger.' + x.type, x) || t('手动执行'))).join('；')
const manual = (r: Row) => (r.mode === 'flow' ? (r.graph?.nodes || []).some((n: Row) => n.type === 'trigger.manual') : (r.triggers || []).some((x: Row) => x.type === 'manual'))
</script>

<template>
  <EntityPage ref="page" entity="scene" no-add no-edit :cols="['name', 'mode', 'enabled', 'runs', 'lastAt']" :action-width="200" @open="(r) => router.push('/scene/' + r.id)">
    <template #tools><el-dropdown v-if="can('scene:create')" trigger="click"><el-button type="primary">{{ $t('新建场景') }}<el-icon class="el-icon--right"><ArrowDown /></el-icon></el-button><template #dropdown><el-dropdown-menu><el-dropdown-item @click="router.push('/scene/new?mode=form')">{{ $t('用表单：当…就…') }}</el-dropdown-item><el-dropdown-item @click="router.push('/scene/new?mode=flow')">{{ $t('用流程图：可以分支、延时、脚本') }}</el-dropdown-item></el-dropdown-menu></template></el-dropdown></template>
    <template #c-name="{ row }"><button class="link" @click="router.push('/scene/' + row.id)">{{ row.name }}</button><div class="dim small cut">{{ when(row) }}</div></template>
    <template #c-enabled="{ row }"><el-switch :model-value="row.enabled" :disabled="!can('scene:update')" size="small" @change="(v: any) => turn(row, v)" /></template>
    <template #actions="{ row }"><button v-if="manual(row) && can('scene:run')" class="link" @click="run(row)">{{ $t('执行') }}</button><button class="link" @click="router.push('/scene-logs?sceneId=' + row.id)">{{ $t('记录') }}</button><button v-if="can('scene:create')" class="link" @click="copyOf(row)">{{ $t('复制') }}</button></template>
  </EntityPage>
</template>
