<script setup lang="ts">
import { Download, Refresh } from '@element-plus/icons-vue'
import { computed, ref, watch } from 'vue'
import History from '../../comp/History.vue'
import Span from '../../comp/Span.vue'
import { download, get, type Row } from '../../lib/api'
import { time } from '../../lib/fmt'
import { drawable, withUnit, type TSL } from '../../lib/tsl'
import { action, show } from '../../lib/ui'

const p = defineProps<{ id: number; tsl: TSL; first?: string }>()
const from = ref(''), to = ref(''), step = ref('auto'), mode = ref('chart'), tick = ref(0), span = ref<InstanceType<typeof Span>>()
const all = computed(() => p.tsl.properties.filter((x) => x.history !== false)), curves = computed(() => all.value.filter(drawable))
const pick = ref<string[]>(p.first ? [p.first] : (curves.value.filter((x) => x.monitor || x.chart).length ? curves.value.filter((x) => x.monitor || x.chart) : curves.value).slice(0, 4).map((x) => x.id))
watch(() => p.first, (v) => v && (pick.value = [v]))
const chosen = computed(() => curves.value.filter((x) => pick.value.includes(x.id)))
const one = ref(p.first || all.value[0]?.id || ''), rows = ref<Row[]>([]), total = ref(0), page = ref(1), busy = ref(false)
const prop = computed(() => all.value.find((x) => x.id === one.value))
async function load() {
  if (mode.value !== 'table' || !one.value || !from.value) return
  busy.value = true
  try {
    const r = await get(`/device/${p.id}/history`, { ident: one.value, from: from.value, to: to.value, page: page.value, size: 50 })
    rows.value = r.rows
    total.value = r.total
  } catch (e) { show(e) } finally { busy.value = false }
}
watch([one, from, to, mode], () => { page.value = 1; void load() })
watch(page, load)
const [save, saving] = action(async () => download(`/device/${p.id}/history/export`, { ident: mode.value === 'table' ? one.value : pick.value.join(','), from: from.value, to: to.value, step: mode.value === 'table' ? '' : step.value }))
const again = () => { span.value!.again(); tick.value++ }
</script>

<template>
  <section class="panel pad">
    <div class="row wrap" style="margin-bottom: 14px">
      <el-radio-group v-model="mode"><el-radio-button value="chart">{{ $t('曲线') }}</el-radio-button><el-radio-button value="table">{{ $t('明细') }}</el-radio-button></el-radio-group>
      <Span ref="span" v-model:from="from" v-model:to="to" />
      <el-select v-if="mode === 'chart'" v-model="pick" multiple collapse-tags collapse-tags-tooltip :max-collapse-tags="3" :multiple-limit="12" :placeholder="$t('选择属性')" style="width: 340px"><el-option v-for="x in curves" :key="x.id" :value="x.id" :label="x.name + (x.unit ? '（' + x.unit + '）' : '')" /></el-select>
      <el-select v-else v-model="one" filterable style="width: 220px"><el-option v-for="x in all" :key="x.id" :value="x.id" :label="x.name" /></el-select>
      <el-select v-if="mode === 'chart'" v-model="step" style="width: 130px"><el-option value="auto" :label="$t('自动间隔')" /><el-option value="60" :label="$t('每分钟')" /><el-option value="600" :label="$t('每 10 分钟')" /><el-option value="3600" :label="$t('每小时')" /><el-option value="86400" :label="$t('每天')" /></el-select>
      <span class="grow" /><el-button :icon="Refresh" :title="$t('刷新')" @click="again" /><el-button :icon="Download" :loading="saving" @click="save">{{ $t('导出') }}</el-button>
    </div>
    <template v-if="mode === 'chart'"><div v-if="!curves.length" class="empty">{{ $t('没有可以画曲线的属性，请看明细。') }}</div><History v-else-if="from" :device="id" :props="chosen" :from="from" :to="to" :step="step" :tick="tick" /></template>
    <template v-else>
      <el-table v-loading="busy" :data="rows" size="small"><el-table-column :label="$t('时间')" width="190"><template #default="{ row }">{{ time(row.t) }}</template></el-table-column><el-table-column :label="prop?.name"><template #default="{ row }">{{ withUnit(prop, prop?.type === 'bool' ? row.n === 1 || row.s === 'true' : row.s || row.n) }}</template></el-table-column></el-table>
      <el-pagination v-model:current-page="page" :total="total" :page-size="50" layout="total, prev, pager, next" background size="small" style="margin-top: 12px; justify-content: flex-end" />
    </template>
  </section>
</template>
