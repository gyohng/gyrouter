<template lang="pug">
section.sec(:class="{ shut: !isOpen }")
  //- The button is there for the keyboard; its click is the header's.
  header(@click="isOpen = !isOpen")
    q-btn.icon.small(
      flat
      :icon="isOpen ? symOutlinedKeyboardArrowDown : symOutlinedChevronRight"
      :aria-expanded="isOpen"
      :aria-label="`${isOpen ? 'Hide' : 'Show'} ${title}`"
    )
    h2 {{ title }}
    span.hint {{ hint }}
    .chips.push
      slot(v-if="!isOpen" name="said")
      slot(name="tool")
  slot(v-if="isOpen")
</template>

<script setup lang="ts">
import { ref } from 'vue'
import {
  symOutlinedChevronRight,
  symOutlinedKeyboardArrowDown,
} from '@quasar/extras/material-symbols-outlined'

// A section of a form that can be folded away; `said` shows what it holds while it is,
// and `tool` a button for it either way.
const props = defineProps<{ title: string; hint?: string; open?: boolean }>()

const isOpen = ref(props.open)
</script>

<style lang="sass" scoped>
.sec
  padding-top: 10px

.shut
  padding-bottom: 10px

header
  cursor: pointer

  > .q-btn
    margin-left: -6px

// what it holds says more than what it is for
.shut header:has(.chips .chip) .hint
  display: none

@media (max-width: 760px)
  .shut .hint
    display: none
</style>
