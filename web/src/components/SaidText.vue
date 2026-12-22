<template lang="pug">
//- What an upstream said, with the addresses in it to follow.
template(v-for="(part, i) in parts" :key="i")
  a(v-if="i % 2" :href="part" target="_blank" rel="noreferrer") {{ part }}
  template(v-else) {{ part }}
</template>

<script setup lang="ts">
import { computed } from 'vue'

// An address ends before the mark that ends its sentence.
const ADDRESS = /(https?:\/\/[^\s"'<>()]*[^\s"'<>().,;:!?])/

const props = defineProps<{ text: string }>()

const parts = computed(() => props.text.split(ADDRESS))
</script>

<style lang="sass" scoped>
a
  text-decoration: underline
  text-underline-offset: 2px
  overflow-wrap: anywhere
</style>
