<template lang="pug">
svg.gyro(:width="size" :height="size" viewBox="0 0 24 24" aria-hidden="true")
  circle(cx="12" cy="12" r="8.25")
  ellipse(cx="12" cy="12" rx="8.25" ry="3.1" transform="rotate(-32 12 12)")
  path(d="M7.6 5L6.2 2.7M16.4 19l1.4 2.3")
  circle.rotor(v-if="!bare" cx="12" cy="12" r="2.4")
</template>

<script setup lang="ts">
defineProps<{ size: number; bare?: boolean }>()
</script>
