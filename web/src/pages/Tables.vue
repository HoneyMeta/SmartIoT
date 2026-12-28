<script setup lang="ts">
// Entities that need no page of their own: a list with a form, and a few differences written down here.
import { computed, ref } from 'vue'
import Detail from '../comp/Detail.vue'
import EntityPage from '../comp/EntityPage.vue'
import Perms from '../comp/Perms.vue'
import RefSelect from '../comp/RefSelect.vue'

const p = defineProps<{ entity: string }>()
interface Extra { tree?: boolean; detail?: boolean; cols?: string[]; filters?: string[]; sort?: string; hint?: string; width?: number }
const extra: Record<string, Extra> = {
  device_group: { tree: true }, category: { tree: true }, dept: { tree: true },
  device_event: { detail: true }, command: { detail: true, cols: ['no', 'deviceId', 'kind', 'ident', 'params', 'status', 'source', 'username', 'error', 'createdAt'] },
  notify_log: { detail: true }, op_log: { detail: true, cols: ['createdAt', 'username', 'kind', 'title', 'ip', 'ok'], filters: ['kind', 'ok'] },
  role: { width: 760, hint: '权限决定能用哪些功能，数据范围决定能看到哪些设备。' },
  dict: { sort: 'type', filters: [], hint: '同一个字典类型的多行组成一组选项。' },
}
const x = computed<Extra>(() => extra[p.entity] || {})
const detail = ref<InstanceType<typeof Detail>>()
</script>

<template>
  <EntityPage v-if="!x.detail" :key="entity" :entity="entity" :tree="x.tree" :cols="x.cols" :filters="x.filters" :sort="x.sort" :form-width="x.width">
    <template #before><p v-if="x.hint" class="lead">{{ $t(x.hint) }}</p></template>
    <template v-if="entity === 'role'" #f-perms="{ model, field }"><el-form-item :label="field.label" class="wide"><p v-if="model.code === 'admin'" class="dim">{{ $t('管理员角色固定拥有全部权限。') }}</p><Perms v-else v-model="model.perms" /></el-form-item></template>
    <template #f-depts="{ model, field, refs }"><el-form-item v-if="model.scope === 'custom'" :label="field.label" class="wide"><RefSelect v-model="model.depts" entity="dept" multiple :refs="refs" /></el-form-item></template>
  </EntityPage>
  <EntityPage v-else :key="entity + '+'" :entity="entity" :cols="x.cols" :filters="x.filters" :sort="x.sort" :action-width="76">
    <template #actions="{ row }"><button class="link" @click="detail!.open(row.id)">{{ $t('详情') }}</button></template>
  </EntityPage>
  <Detail v-if="x.detail" ref="detail" :entity="entity" />
</template>
