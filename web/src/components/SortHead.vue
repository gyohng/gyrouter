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
// the whole cell sorts, not its letters alone
button
  display: block
  width: 100%
  height: 28px
  padding: 0
  border: 0
  background: none
  font: inherit
  text-align: inherit
  color: inherit
  cursor: pointer

  &:hover, span
    color: var(--ink)
</style>
