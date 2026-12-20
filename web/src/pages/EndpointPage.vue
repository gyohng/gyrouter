<template lang="pug">
q-page.column.flex-center(padding)
  .wordmark gyrouter
  .text-caption.text-grey-7 {{ origin }}
</template>

<script setup lang="ts">
const origin = location.origin
</script>

<style lang="sass" scoped>
.wordmark
  font: 600 20px/28px $mono
  letter-spacing: -0.02em
</style>
