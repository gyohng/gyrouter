<template lang="pug">
section.sec(:class="{ shut: !isOpen }")
  header
    q-btn.icon.small(
      flat
      :icon="isOpen ? symOutlinedKeyboardArrowDown : symOutlinedChevronRight"
      :aria-expanded="isOpen"
      :aria-label="`${isOpen ? 'Hide' : 'Show'} ${title}`"
      @click="isOpen = !isOpen"
    )
    h2 {{ title }}
    span.hint {{ hint }}
    .chips.push(v-if="!isOpen")
      slot(name="said")
  slot(v-if="isOpen")
</template>

<script setup lang="ts">
import { ref } from 'vue'
import {
  symOutlinedChevronRight,
  symOutlinedKeyboardArrowDown,
} from '@quasar/extras/material-symbols-outlined'

// A section of a form that can be folded away; `said` shows what it holds while it is.
const props = defineProps<{ title: string; hint?: string; open?: boolean }>()

const isOpen = ref(props.open)
</script>

<style lang="sass" scoped>
header > .q-btn
  margin-left: -6px
</style>
