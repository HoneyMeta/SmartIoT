<script setup lang="ts">
// Names and values, e.g. request headers.
import { Delete, Plus } from '@element-plus/icons-vue'
import { ref, watch } from 'vue'

const p = defineProps<{ names?: [string, string] }>()
const model = defineModel<Record<string, any> | null>()
const rows = ref<[string, string][]>([])
let mine = ''
watch(model, (m) => {
  if (JSON.stringify(m || {}) !== mine) rows.value = Object.entries(m || {}).map(([k, v]) => [k, String(v)])
}, { immediate: true })
function put() {
  const o = Object.fromEntries(rows.value.filter(([k]) => k.trim()).map(([k, v]) => [k.trim(), v]))
  mine = JSON.stringify(o)
  model.value = o
}
</script>

<template>
  <div class="kvs">
    <div v-for="(r, i) in rows" :key="i" class="row"><el-input v-model="r[0]" :placeholder="p.names?.[0] || $t('名称')" @input="put" /><el-input v-model="r[1]" :placeholder="p.names?.[1] || $t('值')" @input="put" /><el-button :icon="Delete" text :title="$t('删除')" @click="(rows.splice(i, 1), put())" /></div>
    <el-button :icon="Plus" size="small" @click="rows.push(['', ''])">{{ $t('添加') }}</el-button>
  </div>
</template>

<style scoped>.kvs { width: 100%; display: grid; gap: 8px; justify-items: start; } .row { width: 100%; }</style>
