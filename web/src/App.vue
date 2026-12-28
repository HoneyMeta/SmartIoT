<script setup lang="ts">
import en from 'element-plus/es/locale/lang/en'
import zh from 'element-plus/es/locale/lang/zh-cn'
import { computed } from 'vue'
import { lang } from './lib/i18n'

const locale = computed(() => (lang.value === 'en-US' ? en : zh))
</script>

<template>
  <el-config-provider :locale="locale" :message="{ max: 3 }">
    <!-- the key redraws everything after a change of language -->
    <router-view :key="lang" />
  </el-config-provider>
</template>
