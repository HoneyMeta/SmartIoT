<script setup lang="ts">
import { ref, computed } from 'vue'
import { get, post, del, type Row } from '../lib/api'
import { action, ok, sure } from '../lib/ui'
import { time } from '../lib/fmt'
import { t } from '../lib/i18n'

const p = defineProps<{ entity: string; restore: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const open = ref(false), rows = ref<Row[]>([]), total = ref(0), page = ref(1), q = ref('')
const url = computed(() => '/recycle/' + p.entity)
const message = computed(() => p.entity === 'device'
  ? t('恢复后设备保持停用，须重新配置接入凭据。')
  : p.entity === 'product' ? t('产品恢复为草稿，保留物模型、脚本和产品点表。设备需单独恢复。')
    : t('恢复后场景保持停用。请检查关联设备，再手动启用。'))
const links = computed<Record<string, string>>(() => ({
  category: t('产品分类'), product: t('产品'), group: t('设备分组'), gateway: t('网关'), channel: t('采集通道'),
  points: t('点表'), scripts: t('解析脚本'), runs: t('场景记录')
}))
const summary = (row: Row) => Object.entries(row.links || {}).filter(([, v]) => Number(v) > 0).map(([k, v]) =>
  links.value[k] + (['category','product','group','gateway','channel'].includes(k) ? ' #' : ' × ') + v).join(' · ') || '—'
const [load, loading] = action(async (n = 1) => {
  const data = await get<Row>(url.value, { page: n, size: 12, q: q.value.trim() })
  rows.value = data.rows || []
  total.value = data.total
  page.value = n
})
const [apply, saving] = action(async (row: Row, recover: boolean) => {
  const confirm = recover ? t('恢复“{0}”？', row.name) : t('彻底删除“{0}”？此操作无法撤销。', row.name)
  if (!(await sure(confirm, recover ? t('恢复') : t('彻底删除'), !recover))) return
  const path = url.value + '/' + row.id
  if (recover) await post(path + '/restore', {})
  else await del(path)
  ok(recover ? t('已恢复') : t('已彻底删除'))
  emit('changed')
  await load(rows.value.length === 1 && page.value > 1 ? page.value - 1 : page.value)
})
</script>

<template>
  <el-button @click="open = true; q = ''; rows = []; load()">{{ $t('回收站') }}</el-button>
  <el-drawer v-model="open" :title="$t('回收站')" size="min(860px, 100vw)" append-to-body destroy-on-close>
    <el-alert type="info" show-icon :closable="false" :title="message" />
    <div class="search">
      <el-input v-model="q" :placeholder="$t('名称或编号')" clearable maxlength="80" @clear="load()" @keyup.enter="load()" />
      <el-button @click="load()">{{ $t('查询') }}</el-button>
    </div>
    <el-table v-loading="loading" :data="rows" row-key="id">
      <el-table-column :label="$t('名称')" min-width="150">
        <template #default="{ row }"><strong>{{ row.name }}</strong><div class="dim">{{ row.code || '#' + row.id }}</div>
          <el-tag v-if="row.reused" type="warning">{{ $t('原编号已被重新使用') }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column :label="$t('删除时的关联')" min-width="175"><template #default="{ row }">{{ summary(row) }}</template></el-table-column>
      <el-table-column :label="$t('删除人和时间')" min-width="165"><template #default="{ row }">{{ row.by }}<div class="dim">{{ time(row.at) }}</div></template></el-table-column>
      <el-table-column width="152" align="right">
        <template #default="{ row }">
          <el-button v-if="restore" link type="primary" :disabled="saving || row.reused" @click="apply(row, true)">{{ $t('恢复') }}</el-button>
          <el-button link type="danger" :disabled="saving" @click="apply(row, false)">{{ $t('彻底删除') }}</el-button>
        </template>
      </el-table-column>
    </el-table>
    <el-pagination v-if="total" layout="total, prev, pager, next" :page-size="12" :current-page="page" :total="total" :pager-count="5" @current-change="load" />
  </el-drawer>
</template>
<style scoped>
.search { display:flex; gap:8px; max-width:420px; margin:16px 0 }
.el-pagination { margin-top:16px; flex-wrap:wrap }
</style>
