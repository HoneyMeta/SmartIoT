<script setup lang="ts">
import { Delete, Plus } from '@element-plus/icons-vue'

const model = defineModel<string[] | null>()
const set = (i: number, v: string) => (model.value = (model.value || []).map((x, n) => (n === i ? v : x)))
</script>

<template>
  <div class="lines">
    <div v-for="(l, i) in model || []" :key="i" class="row">
      <span class="dim">{{ i + 1 }}</span><el-input :model-value="l" @update:model-value="(v: string) => set(i, v)" />
      <el-button :icon="Delete" text :title="$t('删除')" @click="model = (model || []).filter((_, n) => n !== i)" />
    </div>
    <el-button :icon="Plus" size="small" @click="model = [...(model || []), '']">{{ $t('添加一项') }}</el-button>
  </div>
</template>

<style scoped>.lines { width: 100%; display: grid; gap: 8px; justify-items: start; } .row { width: 100%; }</style>
