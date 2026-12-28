<script setup lang="ts">
import { ArrowDown, Edit } from '@element-plus/icons-vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import ConfigForm from '../../comp/ConfigForm.vue'
import EntityForm from '../../comp/EntityForm.vue'
import EntityPage from '../../comp/EntityPage.vue'
import Tone from '../../comp/Tone.vue'
import { del, download, get, post, type Row } from '../../lib/api'
import { productConfig } from '../../lib/forms'
import { t } from '../../lib/i18n'
import { can, label, S } from '../../lib/store'
import { action, ok, show, sure } from '../../lib/ui'
import Access from './Access.vue'
import Points from './Points.vue'
import Scripts from './Scripts.vue'
import Tsl from './Tsl.vue'

const p = defineProps<{ id: string }>()
const route = useRoute(), router = useRouter()
const x = ref<Row>(), refs = ref<any>({}), n = ref<Row>({ total: 0, online: 0 }), tab = ref((route.query.tab as string) || 'tsl'), form = ref<InstanceType<typeof EntityForm>>()
watch(tab, (v) => router.replace({ query: { tab: v } }))
async function load() {
  try {
    const [r, a, b] = await Promise.all([get('/e/product/' + p.id), get('/e/device', { 'f.productId': p.id, size: 1 }), get('/e/device', { 'f.productId': p.id, 'f.state': 'online', size: 1 })])
    x.value = r.row
    refs.value = r.refs
    n.value = { total: a.total, online: b.total }
    S.title = r.row.name
  } catch (e) { show(e) }
}
watch(() => p.id, load, { immediate: true })
onBeforeUnmount(() => (S.title = ''))
const mine = computed(() => can('product:update'))
const polled = computed(() => x.value && (['modbus', 'points'].includes(x.value.codec) || x.value.transport === 'modbus'))
const [release] = action(async () => { const r = await post(`/product/${p.id}/release`); ok(r.status === 'released' ? t('已发布') : t('已改回开发中')); await load() })
const [remove] = action(async () => { if (await sure(t('确定删除“{0}”吗？删除后不能恢复。', x.value!.name), t('删除'))) { await del('/e/product/' + p.id); void router.push('/products') } })
</script>

<template>
  <div v-if="x" class="page">
    <section class="panel top">
      <img v-if="x.image" :src="x.image" alt="" />
      <div class="grow"><div class="row wrap"><h2>{{ x.name }}</h2><Tone of="product_status" :v="x.status" /></div>
        <div class="facts"><span>{{ $t('标识') }} <code>{{ x.key }}</code></span><span>{{ label('node_type', x.nodeType) }}</span><span>{{ label('transport', x.transport) }} · {{ label('codec', x.codec) }}</span><span>{{ label('auth_mode', x.authMode) }}</span><span v-if="x.vendor || x.model">{{ x.vendor }} {{ x.model }}</span>
          <router-link :to="'/devices?productId=' + x.id">{{ $t('{0} 台设备，{1} 台在线', n.total, n.online) }}</router-link></div></div>
      <div class="row"><el-button v-if="mine" :icon="Edit" @click="form!.open(x)">{{ $t('修改') }}</el-button><el-button v-if="mine" :type="x.status === 'released' ? 'default' : 'primary'" @click="release">{{ x.status === 'released' ? $t('改回开发中') : $t('发布') }}</el-button>
        <el-dropdown trigger="click"><el-button>{{ $t('更多') }}<el-icon class="el-icon--right"><ArrowDown /></el-icon></el-button><template #dropdown><el-dropdown-menu><el-dropdown-item @click="download(`/product/${id}/export`)">{{ $t('导出产品') }}</el-dropdown-item><el-dropdown-item v-if="mine && can('product:delete')" divided @click="remove">{{ $t('删除产品') }}</el-dropdown-item></el-dropdown-menu></template></el-dropdown></div>
    </section>
    <el-tabs v-model="tab" style="margin-top: 10px">
      <el-tab-pane :label="$t('物模型')" name="tsl"><Tsl :product="x" :readonly="!mine" @saved="load" /></el-tab-pane>
      <el-tab-pane :label="$t('接入方式')" name="access" lazy><Access :product="x" /></el-tab-pane>
      <el-tab-pane v-if="polled && can('poll_point:read')" :label="$t('采集点表')" name="points" lazy><Points :product="x" /></el-tab-pane>
      <el-tab-pane v-if="can('script:read')" :label="$t('解析脚本')" name="script" lazy><Scripts :product="x" :readonly="!mine || !can('script:update')" /></el-tab-pane>
      <el-tab-pane :label="$t('设备') + ' ' + n.total" name="devices" lazy><EntityPage bare entity="device" :fixed="{ productId: x.id }" :cols="['name', 'code', 'groupId', 'state', 'lastSeen']" :form-hide="['config']" @open="(r) => router.push('/device/' + r.id)" @saved="load"><template #c-state="{ row }"><Tone of="device_state" :v="row.state" /></template></EntityPage></el-tab-pane>
    </el-tabs>
    <EntityForm ref="form" entity="product" :hide="['secret']" @saved="load"><template #f-config="{ model }"><el-divider class="wide" content-position="left">{{ $t('接入参数') }}</el-divider><ConfigForm v-model="model.config" :items="productConfig" :ctx="{ $transport: model.transport, $node: model.nodeType, $codec: model.codec }" /></template></EntityForm>
  </div>
  <div v-else v-loading="true" class="page" style="height: 300px" />
</template>

<style scoped>
.top { display: flex; flex-wrap: wrap; gap: 18px; align-items: center; padding: 16px 20px; } .top img { width: 64px; height: 64px; object-fit: contain; } h2 { font-size: 20px; }
.facts { display: flex; flex-wrap: wrap; gap: 4px 20px; margin-top: 6px; color: var(--dim); font-size: 13.5px; } .facts code { color: var(--text); }
</style>
