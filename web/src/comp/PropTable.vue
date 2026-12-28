<script setup lang="ts">
// Short list of parameters inside a service, an event or a structure.
import { Delete, Plus } from '@element-plus/icons-vue'
import { defineAsyncComponent, ref } from 'vue'
import { propTypes, type Prop } from '../lib/tsl'

const PropForm = defineAsyncComponent(() => import('./PropForm.vue')) // both use each other
defineProps<{ param?: boolean; input?: boolean; readonly?: boolean }>()
const model = defineModel<Prop[] | undefined>()
const form = ref<any>()
let at = -1
function open(i: number) {
  at = i
  form.value?.open(i < 0 ? undefined : model.value![i])
}
function done(p: Prop) {
  const l = [...(model.value || [])]
  if (at < 0) l.push(p)
  else l[at] = p
  model.value = l
}
</script>

<template>
  <div class="pt">
    <div v-for="(x, i) in model || []" :key="i" class="row"><button class="link cut grow" type="button" :disabled="readonly" @click="open(i)">{{ x.name }} <span class="mono dim">{{ x.id }}</span></button><span class="dim small">{{ $t(propTypes[x.type]) }}{{ x.unit ? ' · ' + x.unit : '' }}{{ x.optional ? ' · ' + $t('可不填') : '' }}</span>
      <el-button v-if="!readonly" :icon="Delete" text size="small" :title="$t('删除')" @click="model = (model || []).filter((_, n) => n !== i)" /></div>
    <el-button v-if="!readonly" :icon="Plus" size="small" @click="open(-1)">{{ $t('添加') }}</el-button>
    <PropForm ref="form" param :input="input" :ids="(model || []).map((x) => x.id)" @done="done" />
  </div>
</template>

<style scoped>.pt { width: 100%; display: grid; gap: 6px; justify-items: start; } .row { width: 100%; padding: 2px 10px; border: 1px solid var(--line); border-radius: 6px; line-height: 26px; }</style>
