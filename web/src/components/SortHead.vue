<template lang="pug">
th(
  scope="col"
  :class="{ r: name }"
  :title="name && title"
  :aria-sort="name !== order.by ? 'none' : order.isUp ? 'ascending' : 'descending'"
)
  slot
  button(type="button" @click="arrange")
    | {{ name || title }}
    span(v-if="name === order.by") {{ order.isUp ? '↑' : '↓' }}
</template>

<script setup lang="ts">
import type { Order } from '@/order'

// The head of a column a click sorts by. The names, the column '', begin at A and figures at the
// most; clicked again, it turns. The title is what the names are of, or a word on the figures.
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
  width: 100%
  height: 28px
  padding: 0
  border: 0
  background: none
  font: inherit
  text-align: inherit
  vertical-align: middle
  color: inherit
  cursor: pointer

  &:hover, span
    color: var(--ink)

  span
    margin-left: 2px

// The arrow stands in the space before the next column, and the name stays over its figures.
.r:not([aria-sort='none'])
  position: relative
  overflow: visible

  span
    position: absolute
</style>
