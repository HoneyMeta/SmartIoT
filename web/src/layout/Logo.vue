<script setup lang="ts">
defineProps<{ src?: string; size?: number }>()
</script>

<template>
  <img v-if="src" :src="src" :style="{ height: (size || 28) + 'px', maxWidth: '120px' }" alt="" />
  <svg v-else :width="size || 28" :height="size || 28" viewBox="0 0 64 64" aria-hidden="true">
    <path fill="var(--honey)" d="M32 3 57.1 17.5v29L32 61 6.9 46.5v-29z" />
    <path fill="var(--ink)" d="M32 17.5 44.6 24.7v14.6L32 46.5l-12.6-7.2V24.7z" />
    <circle cx="32" cy="32" r="4.6" fill="var(--honey)" />
  </svg>
</template>
