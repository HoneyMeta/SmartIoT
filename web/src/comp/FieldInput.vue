<script setup lang="ts">
// The control for one field of a form, chosen by the type of the field.
import { computed } from 'vue'
import type { Row } from '../lib/api'
import { opts, type Field } from '../lib/store'
import Code from './Code.vue'
import Cron from './Cron.vue'
import Kv from './Kv.vue'
import Lines from './Lines.vue'
import Perms from './Perms.vue'
import RefSelect from './RefSelect.vue'
import Uploads from './Uploads.vue'

const p = defineProps<{ field: Field; row?: Row; refs?: Record<string, Record<string, string>>; disabled?: boolean }>()
const model = defineModel<any>()
const list = computed(() => opts(p.field.enum || ''))
</script>

<template>
  <el-radio-group v-if="field.enum && list.length <= 3" v-model="model" :disabled="disabled"><el-radio-button v-for="o in list" :key="o.value" :value="o.value">{{ o.label }}</el-radio-button></el-radio-group>
  <el-select v-else-if="field.enum" v-model="model" :disabled="disabled" :clearable="!field.req" value-on-clear="" filterable :placeholder="$t('请选择')"><el-option v-for="o in list" :key="o.value" :value="o.value" :label="o.label" /></el-select>
  <RefSelect v-else-if="field.ref" v-model="model" :entity="field.ref" :multiple="field.type === 'refs'" :disabled="disabled" :names="refs?.[field.ref]" />
  <el-switch v-else-if="field.type === 'bool'" v-model="model" :disabled="disabled" />
  <el-input-number v-else-if="field.type === 'num'" v-model="model" :disabled="disabled" controls-position="right" :value-on-clear="0" />
  <el-date-picker v-else-if="field.type === 'time'" v-model="model" type="datetime" value-format="YYYY-MM-DDTHH:mm:ssZ" format="YYYY-MM-DD HH:mm" :disabled="disabled" />
  <el-input v-else-if="field.type === 'textarea'" v-model="model" type="textarea" :autosize="{ minRows: 3, maxRows: 14 }" :disabled="disabled" :maxlength="field.max || undefined" />
  <Code v-else-if="field.type === 'json' || field.type === 'secretjson'" v-model="model" json height="180px" :readonly="disabled" />
  <Kv v-else-if="field.type === 'secretmap'" v-model="model" />
  <Code v-else-if="field.type === 'code'" v-model="model" height="320px" :readonly="disabled" />
  <Uploads v-else-if="field.type === 'image' || field.type === 'images' || field.type === 'file'" v-model="model" :kind="field.type" :disabled="disabled" />
  <Cron v-else-if="field.type === 'cron'" v-model="model" :optional="!field.req" />
  <el-color-picker v-else-if="field.type === 'color'" v-model="model" />
  <Perms v-else-if="field.type === 'perms'" v-model="model" />
  <Lines v-else-if="field.type === 'lines'" v-model="model" />
  <el-input v-else v-model="model" :disabled="disabled" :type="field.secret ? 'password' : 'text'" :maxlength="field.max || undefined" autocomplete="off" />
</template>
