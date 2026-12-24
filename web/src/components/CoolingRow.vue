<template lang="pug">
.row
  i.st(:class="cooled(c).state")
  .grow
    slot
    .dim {{ cooled(c).text }}
    .hint(v-if="c.class === 'quota'") {{ spentOf(c.key.split('/')[0]) }}
    .hint.quoted
      SaidText(:text="c.message")
  q-btn.small(v-if="remedy(c)" v-close-popup v-bind="remedy(c)")
  q-btn.small(
    v-else
    :label="canAsk(c.key) ? 'Try now' : 'Reset'"
    :loading="retrying.has(c.key)"
    @click="tryAgain([c.key])"
  )
</template>

<script setup lang="ts">
import SaidText from '@/components/SaidText.vue'
import { canAsk, retrying, tryAgain } from '@/retry'
import { spentOf } from '@/stores/quota'
import { cooled, remedy, type Cooling } from '@/stores/state'

// What is cooling down, why, and what to do about it. The slot is its name.
defineProps<{ c: Cooling }>()
</script>

<style lang="sass" scoped>
.row
  display: flex
  align-items: center
  gap: 10px
  padding: 8px 0
  border-top: 1px solid var(--line)

  &:first-child
    padding-top: 0
    border-top: 0

  &:last-child
    padding-bottom: 0

  .st
    align-self: flex-start
    margin-top: 5px

  .dim
    font-size: 12px
</style>
