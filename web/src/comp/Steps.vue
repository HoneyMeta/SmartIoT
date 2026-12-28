<script setup lang="ts">
// What happened in one run of a scene.
import type { Row } from '../lib/api'
import { kindOf } from '../lib/rules'

defineProps<{ steps: Row[] }>()
</script>

<template>
  <p v-if="!steps.length">{{ $t('开始之后没有接着要做的事。检查连线。') }}</p>
  <ol v-else class="st"><li v-for="(s, i) in steps" :key="i" :class="{ bad: s.err }"><div class="row"><b>{{ $t(kindOf(s.type)?.name || s.name || s.type) }}</b><span v-if="s.port === 'yes'" class="dim small">{{ $t('是') }}</span><span v-else-if="s.port === 'no'" class="dim small">{{ $t('否') }}</span><span v-else-if="s.port && s.port !== 'ok'" class="dim small">{{ s.port }}</span><span class="grow" /><small class="dim">{{ s.ms >= 1000 ? (s.ms / 1000).toFixed(1) + ' s' : Math.round(s.ms * 10) / 10 + ' ms' }}</small></div><p v-if="s.err" class="err">{{ s.err }}</p><p v-if="s.text">{{ s.text }}</p></li></ol>
</template>

<style scoped>
.st { list-style: none; margin: 0; padding: 0; } li { position: relative; padding: 0 0 14px 22px; } li::before { content: ''; position: absolute; left: 3px; top: 7px; width: 9px; height: 9px; border-radius: 50%; background: var(--on); } li::after { content: ''; position: absolute; left: 7px; top: 20px; bottom: -3px; width: 1px; background: var(--line); } li:last-child::after { display: none; } li.bad::before { background: var(--bad); }
b { font-weight: 600; font-size: 13.5px; } p { color: var(--dim); font-size: 13px; word-break: break-all; } p.err { color: var(--bad); }
</style>
