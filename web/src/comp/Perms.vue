<script setup lang="ts">
// Picks permissions, grouped the way the menu is.
import { computed, onMounted, ref } from 'vue'
import { get } from '../lib/api'

const model = defineModel<string[] | null>()
const list = ref<{ code: string; label: string; group: string }[]>([]), q = ref('')
onMounted(async () => (list.value = await get('/perms')))
const set = computed(() => new Set(model.value || []))
const all = computed(() => set.value.has('*'))
const groups = computed(() => {
  const m = new Map<string, typeof list.value>()
  for (const p of list.value) if (!q.value || p.label.includes(q.value) || p.group.includes(q.value)) m.set(p.group, [...(m.get(p.group) || []), p])
  return [...m]
})
function put(codes: string[], on: boolean) {
  const s = new Set(set.value)
  for (const c of codes) if (on) s.add(c); else s.delete(c)
  model.value = [...s]
}
const count = (l: { code: string }[]) => l.filter((p) => set.value.has(p.code)).length
</script>

<template>
  <div class="perms">
    <div class="row" style="margin-bottom: 8px">
      <el-checkbox :model-value="all" @change="(v: any) => put(['*'], !!v)">{{ $t('全部功能，包括以后新增的') }}</el-checkbox><span class="grow" />
      <el-input v-if="!all" v-model="q" size="small" clearable :placeholder="$t('查找')" style="width: 150px" />
    </div>
    <template v-if="!all">
      <section v-for="[g, l] in groups" :key="g">
        <el-checkbox :model-value="count(l) === l.length" :indeterminate="count(l) > 0 && count(l) < l.length" @change="(v: any) => put(l.map((p) => p.code), !!v)"><b>{{ g }}</b> <small>{{ count(l) }}/{{ l.length }}</small></el-checkbox>
        <div class="set"><el-checkbox v-for="p in l" :key="p.code" :model-value="set.has(p.code)" @change="(v: any) => put([p.code], !!v)">{{ p.label }}</el-checkbox></div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.perms { width: 100%; border: 1px solid var(--line); border-radius: 8px; padding: 10px 14px; max-height: 460px; overflow: auto; }
section { border-top: 1px solid var(--line); padding: 6px 0; }
.set { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); padding-left: 22px; }
.set .el-checkbox { margin-right: 8px; height: 28px; font-weight: 400; }
small { color: var(--faint); }
</style>
