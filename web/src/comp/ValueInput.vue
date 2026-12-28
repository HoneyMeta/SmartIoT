<script setup lang="ts">
// Entry of a value that a thing model describes: a switch, a number inside its limits, a choice, or several fields.
import { computed } from 'vue'
import { blank, type Prop } from '../lib/tsl'
import Code from './Code.vue'

const p = defineProps<{ prop: Prop; size?: any }>()
const model = defineModel<any>()
const slider = computed(() => p.prop.min !== undefined && p.prop.max !== undefined && p.prop.max > p.prop.min && (p.prop.max - p.prop.min) / (p.prop.step || (p.prop.type === 'int' ? 1 : 0.1)) <= 1000)
const step = computed(() => p.prop.step || (p.prop.type === 'float' ? 10 ** -(p.prop.digits ?? 1) : 1))
const keys = computed(() => Object.entries(p.prop.enum || {}))
// Keys of an enumeration are text in JSON; devices usually want numbers back.
const pick = computed({ get: () => (model.value === undefined || model.value === null ? undefined : String(model.value)), set: (v: any) => (model.value = v !== undefined && /^-?\d+$/.test(v) ? Number(v) : v) })
if (p.prop.type === 'object' && (typeof model.value !== 'object' || !model.value)) model.value = blank(p.prop)
</script>

<template>
  <el-switch v-if="prop.type === 'bool'" v-model="model" :active-text="prop.trueName || $t('开')" :inactive-text="prop.falseName || $t('关')" />
  <el-radio-group v-else-if="prop.type === 'enum' && keys.length <= 4" v-model="pick" :size="size"><el-radio-button v-for="[k, l] in keys" :key="k" :value="k">{{ l }}</el-radio-button></el-radio-group>
  <el-select v-else-if="prop.type === 'enum'" v-model="pick" :size="size"><el-option v-for="[k, l] in keys" :key="k" :value="k" :label="l" /></el-select>
  <div v-else-if="prop.type === 'int' || prop.type === 'float'" class="num">
    <el-slider v-if="slider" v-model="model" :min="prop.min" :max="prop.max" :step="step" class="grow" />
    <el-input-number v-model="model" :min="prop.min" :max="prop.max" :step="step" :precision="prop.type === 'int' ? 0 : undefined" controls-position="right" :size="size" :class="{ short: slider }" /><span v-if="prop.unit" class="dim">{{ prop.unit }}</span>
  </div>
  <el-date-picker v-else-if="prop.type === 'time'" v-model="model" type="datetime" value-format="x" :size="size" @update:model-value="(v: any) => (model = Number(v))" />
  <div v-else-if="prop.type === 'object' && prop.fields?.length" class="obj">
    <label v-for="f in prop.fields" :key="f.id"><span>{{ f.name }}</span><ValueInput v-model="(model ||= {})[f.id]" :prop="f" size="small" /></label>
  </div>
  <Code v-else-if="prop.type === 'array' || prop.type === 'object'" v-model="model" json height="110px" />
  <el-input v-else v-model="model" :maxlength="prop.maxLen || undefined" :size="size" />
</template>

<style scoped>
.num { display: flex; align-items: center; gap: 14px; width: 100%; }
.num .short { width: 120px; flex: none; }
.num .grow { margin-left: 8px; }
.obj { width: 100%; display: grid; gap: 8px; padding: 10px 12px; border: 1px solid var(--line); border-radius: 8px; }
.obj label { display: grid; grid-template-columns: 110px 1fr; align-items: center; gap: 10px; }
.obj label > span { color: var(--dim); }
</style>
