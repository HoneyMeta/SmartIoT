<script setup lang="ts">
import { Refresh, Search } from '@element-plus/icons-vue'
import { computed, ref } from 'vue'
import { del, get, type Row } from '../../lib/api'
import { ago, time } from '../../lib/fmt'
import { t } from '../../lib/i18n'
import { action, ok, sure } from '../../lib/ui'

const rows = ref<Row[]>([]), q = ref('')
const [load, busy] = action(async () => (rows.value = await get('/sessions')))
void load()
const shown = computed(() => rows.value.filter((r) => !q.value || (r.username + r.ip).toLowerCase().includes(q.value.toLowerCase())))
const [kick] = action(async (r: Row) => { if (!(await sure(t('让 {0} 在这台设备上退出登录？', r.username), t('让它下线')))) return; await del('/sessions/' + r.id); ok(t('已下线')); await load() })
const where: Record<string, string> = { web: '网页' }
/** Just enough of the user agent to tell one computer from another. */
function what(a: string) {
  const os = /Windows/.test(a) ? 'Windows' : /iPhone|iPad/.test(a) ? 'iOS' : /Android/.test(a) ? 'Android' : /Mac OS/.test(a) ? 'macOS' : /Linux/.test(a) ? 'Linux' : ''
  const b = /Edg\//.test(a) ? 'Edge' : /Firefox/.test(a) ? 'Firefox' : /Chrome/.test(a) ? 'Chrome' : /Safari/.test(a) ? 'Safari' : ''
  return [os, b].filter(Boolean).join(' · ') || a.slice(0, 40)
}
</script>

<template>
  <div class="page"><div class="panel"><div class="row pad" style="padding-bottom: 10px"><el-input v-model="q" :prefix-icon="Search" clearable :placeholder="$t('账号或地址')" style="width: 220px" /><span class="grow" /><el-button :icon="Refresh" :loading="busy" :title="$t('刷新')" @click="load" /></div>
      <el-table :data="shown" row-key="id"><el-table-column :label="$t('账号')" min-width="150"><template #default="{ row }"><b style="font-weight: 500">{{ row.username }}</b></template></el-table-column><el-table-column :label="$t('在哪登录')" min-width="200"><template #default="{ row }">{{ $t(where[row.client] || row.client) }}　<span class="dim" :title="row.agent">{{ what(row.agent) }}</span></template></el-table-column><el-table-column prop="ip" :label="$t('来源地址')" width="150" />
        <el-table-column :label="$t('最近活动')" width="140"><template #default="{ row }"><span :title="time(row.seenAt)">{{ ago(row.seenAt) }}</span></template></el-table-column><el-table-column :label="$t('登录时间')" width="170"><template #default="{ row }">{{ time(row.createdAt, false) }}</template></el-table-column>
        <el-table-column width="100" align="right"><template #default="{ row }"><button class="link" style="color: var(--bad)" @click="kick(row)">{{ $t('下线') }}</button></template></el-table-column></el-table></div></div>
</template>
