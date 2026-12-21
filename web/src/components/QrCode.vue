<template lang="pug">
svg.qr(:viewBox="`0 0 ${qr.size} ${qr.size}`" role="img" :aria-label="label")
  path(:d="qr.path")
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { encode } from 'uqr'

// A link as a QR code, for a phone to open.
const props = defineProps<{ text: string; label: string }>()

// One square per dark module, inside a quiet border of two.
const qr = computed(() => {
  const { data, size } = encode(props.text, { border: 2 })
  const dark = data.flatMap((row, y) => row.map((on, x) => (on ? `M${x} ${y}h1v1h-1z` : '')))

  return { size, path: dark.join('') }
})
</script>

<style lang="sass" scoped>
.qr
  flex: none
  width: 168px
  height: 168px
  border-radius: var(--radius)
  box-shadow: 0 0 0 1px var(--line)
  shape-rendering: crispEdges

  path
    fill: var(--ink)
</style>
