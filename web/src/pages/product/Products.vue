<script setup lang="ts">
import { Files, Upload } from '@element-plus/icons-vue'
import { computed, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import RefSelect from '../../comp/RefSelect.vue'
import ConfigForm from '../../comp/ConfigForm.vue'
import EntityPage from '../../comp/EntityPage.vue'
import Tone from '../../comp/Tone.vue'
import { get, post, type Row } from '../../lib/api'
import { productConfig } from '../../lib/forms'
import { t } from '../../lib/i18n'
import { can, label } from '../../lib/store'
import { action, bad, ok } from '../../lib/ui'

const router = useRouter(), route = useRoute()
const tpl = reactive({ show: false, list: [] as Row[], cat: '', pick: undefined as Row | undefined, name: '', key: '' })
const cats = computed(() => [...new Set(tpl.list.map((x) => x.category))])
const [gallery] = action(async () => { if (!tpl.list.length) tpl.list = await get('/product_template'); tpl.pick = undefined; tpl.show = true })
if (route.query.template) void gallery()
const choose = (x: Row) => { tpl.pick = x; tpl.name = x.name; tpl.key = '' }
const [use, busy] = action(async () => {
  const r = await post('/product_template/' + tpl.pick!.key, { name: tpl.name, ...(tpl.key ? { key: tpl.key } : {}) })
  tpl.show = false
  ok(t('已建好产品'))
  void router.push('/product/' + r.id)
})
const file = ref<HTMLInputElement>()
const [bring] = action(async (e: Event) => {
  const el = e.target as HTMLInputElement, f = el.files?.[0]
  if (!f) return
  let j: any
  try { j = JSON.parse(await f.text()) } catch { return bad(t('这不是产品导出文件')) } finally { el.value = '' }
  const r = await post('/product/import', j)
  ok(t('已导入'))
  void router.push('/product/' + r.id)
})
</script>

<template>
  <EntityPage entity="product" :cols="['name', 'key', 'categoryId', 'nodeType', 'transport', 'codec', 'status']" :form-hide="['secret']" :add-text="$t('新建产品')" @open="(r) => router.push('/product/' + r.id)" @saved="(id, _, created) => created && router.push('/product/' + id)">
    <template #c-status="{ row }"><Tone of="product_status" :v="row.status" /></template>
    <template #tools><template v-if="can('product:create')"><el-button :icon="Upload" @click="file!.click()">{{ $t('导入产品') }}</el-button><el-button :icon="Files" @click="gallery">{{ $t('从模板新建') }}</el-button><input ref="file" type="file" accept=".json" hidden @change="bring" /></template></template>
    <template #f-childProducts="{ model, field }">
      <el-form-item v-if="model.nodeType === 'gateway'" :label="field.label" class="wide">
        <RefSelect v-model="model.childProducts" entity="product" multiple :placeholder="$t('不限制子产品')" />
        <div class="hint">{{ field.hint }}</div>
      </el-form-item>
      <el-form-item v-else-if="model.childProducts?.length" class="wide"><button type="button" class="link" @click="model.childProducts = []">{{ $t('取消网关的子产品限制') }}</button></el-form-item>
    </template>
    <template #f-config="{ model }"><el-divider class="wide" content-position="left">{{ $t('接入参数') }}</el-divider><ConfigForm v-model="model.config" :items="productConfig" :ctx="{ $transport: model.transport, $node: model.nodeType, $codec: model.codec }" /></template>
  </EntityPage>
  <el-dialog v-model="tpl.show" :title="tpl.pick ? tpl.pick.name : $t('选一个模板')" width="860">
    <template v-if="!tpl.pick">
      <el-radio-group v-model="tpl.cat" style="margin-bottom: 16px"><el-radio-button value="">{{ $t('全部') }}</el-radio-button><el-radio-button v-for="c in cats" :key="c" :value="c">{{ $t(c) }}</el-radio-button></el-radio-group>
      <div class="gal"><button v-for="x in tpl.list.filter((y) => !tpl.cat || y.category === tpl.cat)" :key="x.key" @click="choose(x)"><b>{{ $t(x.name) }}</b><p>{{ $t(x.desc) }}</p><small>{{ label('transport', x.transport) }}<template v-if="x.points"> · {{ $t('{0} 个采集点', x.points) }}</template><template v-if="x.script"> · {{ $t('带解析脚本') }}</template></small></button></div>
    </template>
    <el-form v-else label-position="top" style="max-width: 420px"><p class="dim" style="margin-bottom: 14px">{{ $t(tpl.pick.desc) }}</p><el-form-item :label="$t('产品名称')" required><el-input v-model="tpl.name" /></el-form-item><el-form-item :label="$t('产品标识')"><el-input v-model="tpl.key" :placeholder="$t('留空自动生成')" /><div class="hint">{{ $t('设备连接时要用到，建好后不能改。') }}</div></el-form-item></el-form>
    <template v-if="tpl.pick" #footer><el-button @click="tpl.pick = undefined">{{ $t('换一个') }}</el-button><el-button type="primary" :loading="busy" @click="use">{{ $t('新建') }}</el-button></template>
  </el-dialog>
</template>

<style scoped>
.gal { display: grid; grid-template-columns: repeat(auto-fill, minmax(240px, 1fr)); gap: 12px; max-height: 56vh; overflow: auto; }
.gal button { text-align: left; border: 1px solid var(--line); border-radius: 9px; background: var(--panel); color: var(--text); padding: 13px 15px; cursor: pointer; font: inherit; display: flex; flex-direction: column; gap: 5px; } .gal button:hover { border-color: var(--el-color-primary); }
.gal p { color: var(--dim); font-size: 13px; flex: 1; } .gal small { color: var(--faint); } .gal b { font-weight: 600; }
</style>
