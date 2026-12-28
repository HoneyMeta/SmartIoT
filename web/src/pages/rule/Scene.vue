<script setup lang="ts">
import { Delete, Plus, Share, VideoPlay } from '@element-plus/icons-vue'
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import Code from '../../comp/Code.vue'
import Conds from '../../comp/Conds.vue'
import Flow from '../../comp/Flow.vue'
import NodeForm from '../../comp/NodeForm.vue'
import RefSelect from '../../comp/RefSelect.vue'
import Steps from '../../comp/Steps.vue'
import { get, post, put, type Row } from '../../lib/api'
import { t } from '../../lib/i18n'
import { groups, kindOf, kinds, toGraph, type GNode } from '../../lib/rules'
import { can, S } from '../../lib/store'
import { action, bad, ok, show, sure } from '../../lib/ui'

const p = defineProps<{ id: string }>()
const route = useRoute(), router = useRouter()
const s = ref<Row>(), before = ref(''), picked = ref(''), flow = ref<InstanceType<typeof Flow>>(), isNew = computed(() => p.id === 'new'), readonly = computed(() => !can(isNew.value ? 'scene:create' : 'scene:update'))
const pack = () => { const { name, mode, triggers, conds, actions, graph, silentS, enabled, remark } = s.value!; return { name, mode, triggers, conds, actions, graph, silentS, enabled, remark } }
async function load() {
  if (isNew.value) s.value = { name: '', mode: route.query.mode === 'flow' ? 'flow' : 'form', triggers: [], conds: { match: 'all', items: [] }, actions: [], graph: { nodes: [], edges: [] }, silentS: 0, enabled: true, remark: '' }
  else {
    try {
      const r = (await get('/e/scene/' + p.id)).row
      s.value = { ...r, triggers: r.triggers || [], conds: r.conds || { match: 'all', items: [] }, actions: r.actions || [], graph: { nodes: r.graph?.nodes || [], edges: r.graph?.edges || [] } }
      s.value!.graph.nodes.forEach((n: any, i: number) => { n.x ??= 60 + (i % 4) * 270; n.y ??= 60 + Math.floor(i / 4) * 120; n.data ??= {} })
    } catch (e) { return show(e) }
  }
  before.value = JSON.stringify(pack())
  S.title = s.value?.name || t('新场景')
}
watch(() => p.id, load, { immediate: true })
onBeforeUnmount(() => (S.title = ''))
const dirty = computed(() => !!s.value && JSON.stringify(pack()) !== before.value)
onBeforeRouteLeave(async () => readonly.value || !dirty.value || (await sure(t('改动还没有保存，确定离开吗？'), t('不保存'))))

// The product that starts the scene decides which properties the conditions offer.
const starts = computed<Row[]>(() => (s.value?.mode === 'flow' ? s.value.graph.nodes.filter((n: GNode) => n.type === 'trigger.device').map((n: GNode) => n.data) : (s.value?.triggers || []).filter((x: Row) => x.type === 'device')))
const product = computed(() => starts.value.find((x) => x.product)?.product || 0), first = computed(() => starts.value.find((x) => x.devices?.length)?.devices[0] || 0)
const node = computed<GNode | undefined>(() => s.value?.graph.nodes.find((n: GNode) => n.id === picked.value))
const [save, busy] = action(async () => {
  if (!s.value!.name) return bad(t('请填写场景名称'))
  const b = pack()
  if (isNew.value) {
    const r = await post('/e/scene', b)
    before.value = JSON.stringify(b)
    ok()
    return void router.replace('/scene/' + r.id)
  }
  await put('/e/scene/' + p.id, b)
  before.value = JSON.stringify(b)
  S.title = b.name
  ok()
})
async function draw() {
  if (!(await sure(t('转成流程图后不能再转回表单。'), t('转成流程图'), false))) return
  s.value!.graph = JSON.parse(JSON.stringify(toGraph(s.value!)))
  s.value!.mode = 'flow'
}
const addTrigger = (type: string) => s.value!.triggers.push(kindOf(type)!.blank())
const addAction = (type: string) => s.value!.actions.push({ type, ...kindOf(type)!.blank() })
const shift = (l: Row[], i: number, d: number) => { [l[i], l[i + d]] = [l[i + d], l[i]] }

const tr = reactive({ show: false, device: 0, msg: {} as any, out: undefined as Row | undefined })
const [run, running] = action(async () => {
  tr.out = await post('/scene/try', { scene: pack(), device: tr.device || first.value || 0, msg: tr.msg && Object.keys(tr.msg).length ? tr.msg : {} })
})
const letGo = (e: DragEvent, type: string) => e.dataTransfer?.setData('node', type)
</script>

<template>
  <div v-if="s" class="ed" :class="[s.mode, s.mode + '-mode']">
    <header class="panel">
      <el-input v-model="s.name" :placeholder="$t('场景名称')" class="name" :disabled="readonly" /><el-switch v-model="s.enabled" :active-text="$t('启用')" :disabled="readonly" /><label class="row small dim">{{ $t('静默') }}<el-input-number v-model="s.silentS" :min="0" :controls="false" style="width: 74px" :disabled="readonly" />{{ $t('秒') }}<el-tooltip :content="$t('同一台设备在这段时间内只执行一次。0 表示不限制。')"><span class="q">?</span></el-tooltip></label><span class="grow" />
      <el-button v-if="s.mode === 'form' && !readonly" :icon="Share" @click="draw">{{ $t('转成流程图') }}</el-button><el-button :icon="VideoPlay" @click="tr.show = true">{{ $t('试运行') }}</el-button><el-button v-if="!readonly" type="primary" :loading="busy" :disabled="!dirty" @click="save">{{ $t('保存') }}</el-button>
    </header>
    <div v-if="s.mode === 'form'" class="form">
      <section class="panel pad"><h3><i style="background: var(--honey)" />{{ $t('什么时候') }}</h3><p v-if="s.triggers.length > 1" class="dim small">{{ $t('满足任意一个就开始') }}</p>
        <el-form label-position="top" :disabled="readonly"><div v-for="(x, i) in s.triggers" :key="i" class="item"><div class="row"><b class="grow">{{ $t(kindOf('trigger.' + x.type)?.name || x.type) }}</b><el-button :icon="Delete" text :title="$t('删除')" @click="s.triggers.splice(i, 1)" /></div><NodeForm v-model="s.triggers[i]" :type="'trigger.' + x.type" /></div></el-form>
        <div v-if="!readonly" class="adds"><el-button v-for="k in kinds.filter((y) => y.group === 'trigger')" :key="k.type" :icon="Plus" size="small" @click="addTrigger(k.type)">{{ $t(k.name) }}</el-button></div></section>
      <section class="panel pad"><h3><i style="background: #6f56c0" />{{ $t('并且满足（可不填）') }}</h3><el-form :disabled="readonly"><Conds v-model="s.conds" :product="product" :first="first" /></el-form></section>
      <section class="panel pad"><h3><i style="background: #1b9a5e" />{{ $t('就做这些') }}</h3>
        <el-form label-position="top" :disabled="readonly"><div v-for="(x, i) in (s.actions as Row[])" :key="i" class="item"><div class="row"><b class="grow">{{ i + 1 }}. {{ $t(kindOf(x.type)?.name || x.type) }}</b><el-button text size="small" :disabled="!i" @click="shift(s.actions, i, -1)">↑</el-button><el-button text size="small" :disabled="i === s.actions.length - 1" @click="shift(s.actions, i, 1)">↓</el-button><el-button :icon="Delete" text :title="$t('删除')" @click="s.actions.splice(i, 1)" /></div><NodeForm v-model="s.actions[i]" :type="x.type" :product="product" :first="first" /></div></el-form>
        <div v-if="!readonly" class="adds"><el-button v-for="k in kinds.filter((y) => y.form)" :key="k.type" :icon="Plus" size="small" @click="addAction(k.type)">{{ $t(k.name) }}</el-button></div></section>
    </div>
    <div v-else class="work">
      <aside v-if="!readonly" class="panel pal"><template v-for="(q, k) in groups" :key="k"><h4>{{ $t(q.name) }}</h4><button v-for="x in kinds.filter((y) => y.group === k)" :key="x.type" draggable="true" :title="$t(x.hint)" :style="{ '--c': q.color }" @dragstart="letGo($event, x.type)" @click="flow!.add(x.type)">{{ $t(x.name) }}</button></template></aside>
      <div class="panel canvas"><Flow ref="flow" v-model="s.graph" v-model:picked="picked" :readonly="readonly" :product="product" :steps="tr.out?.steps" /></div>
      <aside v-if="node" class="panel pad side"><div class="row" style="margin-bottom: 12px"><h3 class="grow">{{ $t(kindOf(node.type)?.name || node.type) }}</h3><el-button v-if="!readonly" :icon="Delete" text :title="$t('删除')" @click="flow!.drop(node.id)" /></div><p class="hint" style="margin: -8px 0 12px">{{ $t(kindOf(node.type)?.hint || '') }}</p><el-form label-position="top" :disabled="readonly"><el-form-item :label="$t('名称')"><el-input v-model="node.name" :placeholder="$t(kindOf(node.type)?.name || '')" /></el-form-item><NodeForm :key="node.id" v-model="node.data" :type="node.type" :product="product" :first="first" /></el-form></aside>
    </div>
    <el-drawer v-model="tr.show" :title="$t('试运行')" size="min(460px, 100vw)" append-to-body><el-form label-position="top"><p class="dim" style="margin-bottom: 12px">{{ $t('按现在的内容走一遍，不会真的控制设备、发通知。') }}</p><el-form-item :label="$t('用哪台设备')"><RefSelect v-model="tr.device" entity="device" :filter="product ? { productId: product } : undefined" /></el-form-item><el-form-item :label="$t('假设收到的数据（可不填）')"><Code v-model="tr.msg" json height="120px" /><div class="hint">{{ $t('例如') }} <code>{"props": {"temp": 40}}</code></div></el-form-item></el-form>
      <el-button type="primary" :icon="VideoPlay" :loading="running" @click="run">{{ $t('运行') }}</el-button>
      <div v-if="tr.out" style="margin-top: 20px"><el-alert v-if="!tr.out.start" type="info" :closable="false" :title="$t('触发条件不满足，不会开始')" :description="tr.out.text" /><Steps v-else :steps="tr.out.steps" /></div></el-drawer>
  </div>
</template>

<style scoped>
.ed { display: flex; flex-direction: column; gap: 14px; padding: 14px 18px; } .ed.flow { height: 100%; } header { display: flex; flex-wrap: wrap; align-items: center; gap: 10px 14px; padding: 10px 14px; } header .el-button + .el-button { margin-left: 0; } .name { width: 260px; } .form-mode .name { width: 200px; } .q { width: 16px; height: 16px; border-radius: 50%; border: 1px solid var(--faint); color: var(--faint); font-size: 11px; line-height: 15px; text-align: center; }
.form { display: grid; gap: 14px; max-width: 900px; width: 100%; } h3 { font-size: 15px; font-weight: 600; display: flex; align-items: center; gap: 9px; } .form h3 { margin-bottom: 12px; } h3 i { width: 4px; height: 16px; border-radius: 2px; } .item { border: 1px solid var(--line); border-radius: 9px; padding: 10px 14px 2px; margin-bottom: 12px; } .item > .row { margin-bottom: 6px; } .item b { font-weight: 600; } .adds { display: flex; flex-wrap: wrap; gap: 8px; } .adds .el-button { margin: 0; }
.work { flex: 1; min-height: 480px; display: flex; gap: 14px; } .pal { width: 136px; flex: none; padding: 6px 12px 14px; overflow: auto; } .pal h4 { font-size: 12px; color: var(--dim); font-weight: 500; margin: 12px 0 6px; } .pal button { display: block; width: 100%; text-align: left; margin-bottom: 6px; padding: 5px 10px; border: 1px solid var(--line); border-left: 3px solid var(--c); border-radius: 6px; background: var(--panel); color: var(--text); font: inherit; font-size: 13px; cursor: grab; } .pal button:hover { background: var(--panel-2); }
.canvas { flex: 1; min-width: 0; overflow: hidden; } .side { width: 390px; flex: none; overflow: auto; } @media (max-width: 1100px) { .ed.flow { height: auto; } .work { flex-direction: column; } .pal { width: auto; } .pal button { display: inline-block; width: auto; margin-right: 6px; } .canvas { flex: none; height: 460px; } .side { width: auto; } }
</style>
