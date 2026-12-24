<template lang="pug">
.save(v-if="isNew || changes.length")
  q-btn(v-if="changes.length" flat :aria-expanded="isOpen" @click="isOpen = !isOpen")
    | {{ count(changes.length, 'unsaved change') }}
    q-icon.right(:name="isOpen ? symOutlinedKeyboardArrowDown : symOutlinedKeyboardArrowUp")
  span.hint(v-else) Not saved yet

  .lane.push
    q-btn(v-if="changes.length" label="Discard" @click="toss")
    q-btn(
      type="submit"
      color="dark"
      label="Save"
      :title="chord('S')"
      :loading="isBusy || isStoring"
    )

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
import { chord } from '@/chord'
import type { Change } from '@/diff'
import { count, masked } from '@/format'
import { config, credentialName, type Target } from '@/stores/config'
import { changes, isStoring, toss } from '@/unsaved'
import { written } from '@/yaml'

// The foot of an editor's form: there while something is not saved, and what that is.
// isBusy: it is to be saved once more is filled in. A button that spins takes no press.
defineProps<{ isNew: boolean; isBusy?: boolean }>()

const isOpen = ref(false)

function told({ path }: Change, v: unknown) {
  if (v === undefined || ['""', '[]', '{}'].includes(JSON.stringify(v))) return 'unset'
  if (path === 'key') return masked(v as string)
  if (path === 'env' || path === 'headers')
    return (v as string).replace(/(?<=[=: ])\S{16,}/g, value => masked(value))

  // the form shows these by name
  if (path.endsWith('credential')) return credentialName(v as string)
  if (path === 'policy') return config.policies.find(p => p.id === v)?.name ?? (v as string)
  if (/^targets \d+$/.test(path)) return toldTarget(v as Target)

  if (typeof v === 'string') return v
  if (Array.isArray(v) && typeof v[0] !== 'object') return v.join(', ')

  // More than one line begins on a line of its own.
  const text = written(v)
  return text.includes('\n') ? `\n${text}` : text
}

function toldTarget({ use, credential, model }: Target) {
  return use || [credentialName(credential ?? ''), model].filter(Boolean).join(' / ') || 'unset'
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
  padding: 10px 20px 10px 12px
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
  white-space: pre-wrap

del
  color: var(--ink-3)
</style>
