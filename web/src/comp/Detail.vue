<script setup lang="ts">
// Side panel with every field of a row that cannot be changed: commands, log entries and the like.
import { ref } from 'vue'
import { get, type Row } from '../lib/api'
import { ent } from '../lib/store'
import FieldView from './FieldView.vue'

const p = defineProps<{ entity: string; title?: string }>()
const shown = ref(false), row = ref<Row>({}), refs = ref<any>({})
async function open(id: number) {
  const r = await get(`/e/${p.entity}/${id}`)
  row.value = r.row
  refs.value = r.refs
  shown.value = true
}
const has = (v: any) => v !== '' && v !== null && v !== undefined && !(Array.isArray(v) && !v.length)
defineExpose({ open })
</script>

<template>
  <el-drawer v-model="shown" size="min(100vw, 620px)" :title="title || ent(entity).label" append-to-body>
    <div class="kv" style="row-gap: 12px"><template v-for="f in ent(entity).fields" :key="f.name"><template v-if="has(row[f.name])"><span>{{ f.label }}</span><div style="min-width: 0"><FieldView :field="f" :value="row[f.name]" :refs="refs" full /></div></template></template></div>
    <slot :row="row" :refs="refs" />
  </el-drawer>
</template>
