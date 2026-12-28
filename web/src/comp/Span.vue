<script setup lang="ts">
// Period of time: the usual ones with one click, or exact limits.
import { ref, watch } from 'vue'
import { t } from '../lib/i18n'

const p = defineProps<{ hours?: number; choices?: number[] }>()
const from = defineModel<string>('from', { required: true }), to = defineModel<string>('to', { required: true })
const quick = ref<number>(p.hours || 24), range = ref<[Date, Date]>()
const name = (h: number) => (h < 1 ? t('{0} 分钟', h * 60) : h < 48 ? t('{0} 小时', h) : t('{0} 天', h / 24))
function set(h: number) {
  const b = new Date()
  to.value = b.toISOString()
  from.value = new Date(+b - h * 3600000).toISOString()
}
watch(quick, (h) => h && set(h), { immediate: true })
function pick(r: [Date, Date] | null) {
  if (!r) return void (quick.value = p.hours || 24)
  quick.value = 0
  from.value = r[0].toISOString()
  to.value = r[1].toISOString()
}
defineExpose({ again: () => quick.value && set(quick.value) })
</script>

<template>
  <div class="row wrap">
    <el-radio-group v-model="quick" @change="range = undefined"><el-radio-button v-for="h in choices || [1, 24, 168, 720]" :key="h" :value="h">{{ name(h) }}</el-radio-button></el-radio-group>
    <el-date-picker v-model="range" type="datetimerange" format="MM-DD HH:mm" :start-placeholder="$t('开始时间')" :end-placeholder="$t('结束时间')" style="width: 270px; flex: none" @change="pick" />
  </div>
</template>
