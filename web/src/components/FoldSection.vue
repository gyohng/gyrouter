<template lang="pug">
section.sec(ref="section" :class="{ shut: !isOpen }")
  //- The button is there for the keyboard; its click is the header's.
  header(@click="turn")
    q-btn.icon.small(
      flat
      :icon="isOpen ? symOutlinedKeyboardArrowDown : symOutlinedChevronRight"
      :aria-expanded="isOpen"
      :aria-label="`${isOpen ? 'Hide' : 'Show'} ${title}`"
    )
    h2 {{ title }}
    span.hint {{ isOpen || !$slots.said ? hint : 'None set.' }}
    .chips.push
      slot(v-if="!isOpen" name="said")
      slot(name="tool")
  slot(v-if="isOpen")
</template>

<script setup lang="ts">
import { ref, useTemplateRef } from 'vue'
import {
  symOutlinedChevronRight,
  symOutlinedKeyboardArrowDown,
} from '@quasar/extras/material-symbols-outlined'
import { refused } from '@/refused'

// A section of a form that can be folded away; `said` shows what it holds while it is, in
// chips, and `tool` a button for it either way.
const props = defineProps<{ title: string; hint?: string; open?: boolean }>()

const isOpen = ref(props.open)
const section = useTemplateRef('section')

function turn() {
  if (!refused(section.value!)) isOpen.value = !isOpen.value
}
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

.shut header:has(.chips .chip) .hint
  display: none

@media (max-width: 760px)
  .shut .hint
    display: none
</style>
