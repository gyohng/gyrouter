<template lang="pug">
.save(v-if="isNew || changes.length")
  q-btn(v-if="changes.length" flat :aria-expanded="isOpen" @click="isOpen = !isOpen")
    | {{ count(changes.length, 'unsaved change') }}
    q-icon.right(:name="isOpen ? symOutlinedKeyboardArrowDown : symOutlinedKeyboardArrowUp")
  span.hint(v-else) Not saved yet

  .lane.push
    q-btn(v-if="changes.length" label="Discard" @click="emit('discard')")
    q-btn(type="submit" color="dark" label="Save" title="⌘S")

  dl(v-if="isOpen && changes.length")
    template(v-for="c in changes" :key="c.path")
      dt {{ c.path }}
      dd.mono
        del {{ told(c, c.was) }}
        | &nbsp;→ {{ told(c, c.now) }}
</template>

<script setup lang="ts">
import { ref } from 'vue'
import {
  symOutlinedKeyboardArrowDown,
  symOutlinedKeyboardArrowUp,
} from '@quasar/extras/material-symbols-outlined'
import { isUnset, type Change } from '@/diff'
import { count, masked } from '@/format'
import { changes } from '@/unsaved'

// The foot of an editor's form: there while something is not saved, and what that is.
defineProps<{ isNew: boolean }>()
const emit = defineEmits<{ discard: [] }>()

const isOpen = ref(false)

function told({ path }: Change, v: unknown) {
  if (isUnset(v) && v !== false) return 'unset'

  const text = typeof v === 'string' ? v : JSON.stringify(v)
  return path === 'key' ? masked(text) : text
}
</script>

<style lang="sass" scoped>
.save
  position: sticky
  bottom: 0
  z-index: 2
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: 8px
  padding: 10px 12px
  border-top: 1px solid var(--line)
  background: var(--paper)

  .hint
    padding-left: 8px

dl
  display: grid
  grid-template-columns: minmax(80px, auto) minmax(0, 1fr)
  gap: 6px 16px
  width: 100%
  max-height: 40vh
  padding: 4px 8px
  overflow: auto
  font-size: 12px
  line-height: 18px

dt
  color: var(--ink-3)

dd
  overflow-wrap: anywhere

del
  color: var(--ink-3)
</style>
