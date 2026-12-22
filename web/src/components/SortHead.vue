<template lang="pug">
th(
  scope="col"
  :class="{ r: name }"
  :aria-sort="name !== order.by ? 'none' : order.isUp ? 'ascending' : 'descending'"
)
  button(type="button" @click="arrange")
    | {{ name || title }}
    span(v-if="name === order.by") {{ order.isUp ? ' ↑' : ' ↓' }}
</template>

<script setup lang="ts">
import type { Order } from '@/order'

// The head of a column a click sorts by. The names, the column '', begin at A and figures at the
// most; clicked again, it turns.
const props = defineProps<{ name: string; title?: string }>()
const order = defineModel<Order>({ required: true })

function arrange() {
  const { by, isUp } = order.value
  order.value = { by: props.name, isUp: props.name === by ? !isUp : !props.name }
}
</script>

<style lang="sass" scoped>
button
  padding: 0
  border: 0
  background: none
  font: inherit
  color: inherit
  cursor: pointer

  &:hover, span
    color: var(--ink)
</style>
