<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import Uploads from '../../comp/Uploads.vue'
import { get, put, type Row } from '../../lib/api'
import { t } from '../../lib/i18n'
import { loadMe, loadPublic } from '../../lib/store'
import { action, ok, sure } from '../../lib/ui'

const list = ref<Row[]>([]), v = reactive<Record<string, string>>({}), was = ref<Record<string, string>>({})
const [load] = action(async () => { list.value = await get('/settings'); for (const x of list.value) v[x.key] = x.value; was.value = { ...v } })
void load()
const groups = computed(() => { const m = new Map<string, Row[]>(); for (const x of list.value) m.set(x.group, [...(m.get(x.group) || []), x]); return [...m] })
const changed = computed(() => list.value.filter((x) => v[x.key] !== was.value[x.key]).map((x) => x.key))
const [save, busy] = action(async () => { await put('/settings', Object.fromEntries(changed.value.map((k) => [k, v[k] ?? '']))); was.value = { ...v }; ok(); await Promise.all([loadMe(), loadPublic()]) })
onBeforeRouteLeave(async () => !changed.value.length || (await sure(t('改动还没有保存，确定离开吗？'), t('不保存'))))
// Settings with a few fixed values; the rest are plain fields.
const picks: Record<string, [string, string][]> = { lang: [['zh-CN', '中文'], ['en-US', 'English']] }
const jump = (i: number) => document.getElementById('g' + i)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
</script>

<template>
  <div class="page two"><nav class="panel"><button v-for="([g], i) in groups" :key="g" @click="jump(i)">{{ g }}</button></nav>
    <el-form label-position="top" @submit.prevent="save"><section v-for="([g, l], i) in groups" :id="'g' + i" :key="g" class="panel pad"><h3>{{ g }}</h3><div class="grid"><el-form-item v-for="x in l" :key="x.key" :label="x.type === 'bool' ? '' : x.label" :class="{ wide: x.type === 'image' || x.key === 'copyright' }">
          <el-checkbox v-if="x.type === 'bool'" :model-value="v[x.key] === 'true'" @update:model-value="(b: any) => (v[x.key] = b ? 'true' : 'false')">{{ x.label }}</el-checkbox>
          <Uploads v-else-if="x.type === 'image'" v-model="v[x.key]" kind="image" pub />
          <el-select v-else-if="picks[x.key]" v-model="v[x.key]"><el-option v-for="[k, n] in picks[x.key]" :key="k" :value="k" :label="$t(n)" /></el-select>
          <el-input-number v-else-if="x.type === 'num'" :model-value="Number(v[x.key] || 0)" :min="0" controls-position="right" @update:model-value="(n: any) => (v[x.key] = String(n ?? 0))" />
          <el-input v-else v-model="v[x.key]" :type="x.secret ? 'password' : 'text'" autocomplete="new-password" />
          <div v-if="x.hint" class="hint">{{ x.hint }}</div></el-form-item></div></section>
      <footer :class="{ on: changed.length }"><span class="grow">{{ $t('改了 {0} 项', changed.length) }}</span><el-button @click="Object.assign(v, was)">{{ $t('撤销') }}</el-button><el-button type="primary" :loading="busy" native-type="submit">{{ $t('保存') }}</el-button></footer></el-form></div>
</template>

<style scoped>
.two { display: grid; grid-template-columns: 150px minmax(0, 860px); gap: 16px; align-items: start; } nav { position: sticky; top: 18px; padding: 8px; display: grid; } nav button { font: inherit; text-align: left; border: 0; background: none; color: var(--text); padding: 7px 12px; border-radius: 6px; cursor: pointer; } nav button:hover { background: var(--panel-2); color: var(--el-color-primary); }
section { margin-bottom: 14px; scroll-margin-top: 18px; } h3 { font-size: 15px; font-weight: 600; margin-bottom: 14px; } .grid { display: grid; grid-template-columns: 1fr 1fr; gap: 0 22px; align-items: start; } .wide { grid-column: 1 / -1; }
footer { position: sticky; bottom: 14px; display: flex; align-items: center; gap: 10px; background: var(--ink); color: #fff; border-radius: 10px; padding: 12px 18px; box-shadow: var(--shade); opacity: 0; transform: translateY(14px); pointer-events: none; transition: .18s; } footer.on { opacity: 1; transform: none; pointer-events: auto; } footer .el-button + .el-button { margin: 0; }
@media (max-width: 860px) { .two { grid-template-columns: 1fr; } nav { display: none; } .grid { grid-template-columns: 1fr; } }
.hint { width: 100%; }
</style>
