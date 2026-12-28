<script setup lang="ts">
// A state in words with a coloured dot. The same value has the same colour everywhere.
import { computed } from 'vue'
import { label } from '../lib/store'

const p = defineProps<{ of?: string; v: any; text?: string }>()
const tones: Record<string, string> = {}
for (const [tone, list] of Object.entries({
  on: 'ok online running released active ready closed done', bad: 'failed error critical fault urgent', hot: 'serious high',
  warn: 'warn timeout suspended open stopping revoked', info: 'sent doing info downloading installing notified assigned recovered test normal',
  off: 'pending draft never stopped disabled offline cancelled ignored retired unknown low',
})) for (const x of list.split(' ')) tones[x] = tone
const tone = computed(() => (typeof p.v === 'boolean' ? (p.v ? 'on' : 'off') : tones[p.v] || ''))
</script>

<template>
  <span class="tone" :class="tone"><i />{{ text ?? (of ? label(of, v) : v) }}</span>
</template>

<style scoped>
.tone { display: inline-flex; align-items: center; gap: 7px; white-space: nowrap; }
i { width: 8px; height: 8px; border-radius: 50%; background: var(--faint); flex: none; }
.on i { background: var(--on); } .bad i { background: var(--bad); } .hot i { background: var(--hot); } .warn i { background: var(--warn); } .info i { background: var(--info); }
.off i { background: none; box-shadow: inset 0 0 0 2px var(--off); }
.bad { color: var(--bad); font-weight: 500; }
</style>
