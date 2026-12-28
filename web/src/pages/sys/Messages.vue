<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { get, post, type Row } from '../../lib/api'
import { ago, time } from '../../lib/fmt'
import { live } from '../../lib/live'
import { S } from '../../lib/store'
import { action } from '../../lib/ui'

const rows = ref<Row[]>([]), total = ref(0), page = ref(1), only = ref(false), router = useRouter()
const [load, busy] = action(async () => { const r = await get('/messages', { page: page.value, size: 20, unread: only.value || undefined }); rows.value = r.rows; total.value = r.total; S.unread = r.unread })
void load()
watch(page, () => void load())
watch(only, () => { if (page.value === 1) void load(); else page.value = 1 })
live({ kinds: ['user.' + S.me!.userId], on: () => void load() })
const [open] = action(async (m: Row) => { if (!m.readAt) { await post('/messages/read', { ids: [m.id] }); m.readAt = new Date().toISOString(); S.unread = Math.max(0, S.unread - 1) } if (/^https?:/.test(m.link || '')) window.open(m.link, '_blank', 'noopener'); else if (m.link) void router.push(m.link) })
const [all] = action(async () => { await post('/messages/read', {}); await load() })
</script>

<template>
  <div class="page" style="max-width: 980px; margin: 0"><div v-loading="busy && !rows.length" class="panel"><div class="row pad" style="border-bottom: 1px solid var(--line)"><el-radio-group v-model="only"><el-radio-button :value="false">{{ $t('全部') }}</el-radio-button><el-radio-button :value="true">{{ $t('未读') }} {{ S.unread || '' }}</el-radio-button></el-radio-group><span class="grow" /><el-button :disabled="!S.unread" @click="all">{{ $t('全部已读') }}</el-button></div>
      <button v-for="m in rows" :key="m.id" class="m" :class="{ new: !m.readAt }" @click="open(m)"><i /><div class="grow"><b>{{ m.title }}</b><p v-if="m.content">{{ m.content }}</p></div><small :title="time(m.createdAt)">{{ ago(m.createdAt) }}</small></button><p v-if="!rows.length && !busy" class="empty">{{ only ? $t('没有未读消息') : $t('还没有消息') }}</p>
      <div v-if="total > 20" class="pad row" style="justify-content: flex-end"><el-pagination v-model:current-page="page" :page-size="20" :total="total" layout="total, prev, pager, next" /></div></div></div>
</template>

<style scoped>
.m { width: 100%; display: flex; gap: 12px; align-items: flex-start; text-align: left; font: inherit; color: var(--dim); background: none; border: 0; border-bottom: 1px solid var(--line); padding: 13px 18px; cursor: pointer; } .m:hover { background: var(--panel-2); } .m i { flex: none; width: 8px; height: 8px; border-radius: 50%; margin-top: 7px; } .m.new { color: var(--text); } .m.new i { background: var(--honey); } .m b { font-weight: 400; } .m.new b { font-weight: 600; } .m p { color: var(--dim); font-size: 13px; } .m small { color: var(--dim); white-space: nowrap; }
</style>
