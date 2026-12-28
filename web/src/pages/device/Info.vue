<script setup lang="ts">
import { computed } from 'vue'
import FieldView from '../../comp/FieldView.vue'
import type { Row } from '../../lib/api'
import { ent, label } from '../../lib/store'

const p = defineProps<{ d: Row }>()
const refs = computed(() => ({ product: { [p.d.product.id]: p.d.product.name }, device_group: { [p.d.device.groupId]: p.d.refs.device_group }, device: { [p.d.device.gatewayId]: p.d.refs.device }, channel: { [p.d.device.channelId]: p.d.refs.channel } }))
const skip = ['secret', 'reported', 'desired', 'image', 'state']
const list = computed(() => ent('device').fields.filter((f) => !skip.includes(f.name) && ![undefined, null, '', 0].includes(p.d.device[f.name]) && !(f.name === 'config' && !Object.keys(p.d.device.config || {}).length)))
</script>

<template>
  <section class="panel pad"><div class="kv wide">
    <template v-for="f in list" :key="f.name"><span>{{ f.label }}</span><div><FieldView :field="f" :value="d.device[f.name]" :refs="refs as any" full /></div></template>
    <span>{{ $t('接入方式') }}</span><div>{{ label('transport', d.product.transport) }} · {{ label('codec', d.product.codec) }}</div>
    <template v-if="d.refs.dept"><span>{{ $t('部门') }}</span><div>{{ d.refs.dept }}</div></template>
  </div></section>
</template>

<style scoped>.wide { grid-template-columns: max-content minmax(0, 1fr) max-content minmax(0, 1fr); gap: 12px 24px; } @media (max-width: 800px) { .wide { grid-template-columns: max-content 1fr; } } .wide > span { color: var(--dim); }</style>
