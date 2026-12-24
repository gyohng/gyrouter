<template lang="pug">
th(
  scope="col"
  :class="{ r: name }"
  :title="name && title"
  :aria-sort="name !== order.by ? 'none' : order.isUp ? 'ascending' : 'descending'"
)
  slot
  button(type="button" @click="arrange")
    span(v-if="name && name === order.by") {{ arrow }}
    | {{ name || title }}
    span(v-if="!name && !order.by") {{ arrow }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { Order } from '@/order'

// The head of a column a click sorts by. The names, the column '', begin at A and figures at the
// most; clicked again, it turns. The title is what the names are of, or a word on the figures.
const props = defineProps<{ name: string; title?: string }>()
const order = defineModel<Order>({ required: true })

const arrow = computed(() => (order.value.isUp ? '↑' : '↓'))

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

// The arrow stands in the space before the name, which stays over its figures.
.r:not([aria-sort='none'])
  position: relative
  overflow: visible

  span
    position: absolute
    margin-left: -12px
</style>
