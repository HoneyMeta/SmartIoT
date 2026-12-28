<script setup lang="ts">
// Settings that few devices need, folded away.
import { ref } from 'vue'
import { type Row } from '../lib/api'
import { deviceConfig } from '../lib/forms'
import ConfigForm from './ConfigForm.vue'

defineProps<{ model: Row }>()
const open = ref<string[]>([])
</script>

<template>
  <div class="wide conf">
    <el-collapse v-model="open"><el-collapse-item name="more" :title="$t('更多')">
      <ConfigForm v-model="model.config" :items="deviceConfig" />
    </el-collapse-item></el-collapse>
  </div>
</template>

<style scoped>.conf { padding-bottom: 20px; } .el-collapse { margin-top: 14px; border: 0; }</style>
