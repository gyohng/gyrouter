<template lang="pug">
q-input.mono(
  :model-value="text"
  :rules="[problem]"
  type="textarea"
  placeholder="YAML or JSON"
  aria-label="Extra fields"
  hide-bottom-space
  autogrow
  outlined
  dense
  @update:model-value="take"
)
  template(v-if="text" #append)
    q-btn.small(flat :label="isRaw ? 'Show YAML' : 'Show JSON'" @click="isRaw = !isRaw")
</template>

<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { halfTyped } from '@/unsaved'
import { isRaw, read, written } from '@/yaml'

// An object typed as YAML or JSON; an empty field is no object at all. What was typed reaches
// the model only while it parses, and the rule keeps a form from being saved while it
// does not.
const model = defineModel<Record<string, unknown>>()
const text = ref(model.value ? written(model.value) : '')

function parsed(s: string) {
  if (!s.trim()) return undefined

  const v = read(s)
  if (typeof v !== 'object' || v === null || Array.isArray(v)) throw new Error('not an object')

  return v as Record<string, unknown>
}

function problem(s: string) {
  try {
    parsed(s)
    return true
  } catch (e) {
    return `This has to be an object in YAML or JSON: ${(e as Error).message}`
  }
}

// The text is written anew where the object was changed from elsewhere, or is to be shown the
// other way; not while it is being typed, nor while it says nothing yet.
watch([model, isRaw], ([now], [, wasRaw]) => {
  if (problem(text.value) !== true) return

  const isTyped = JSON.stringify(parsed(text.value)) === JSON.stringify(now)
  if (!isTyped || isRaw.value !== wasRaw) text.value = now ? written(now) : ''
})

function take(v: string | number | null) {
  text.value = String(v ?? '')
  if (problem(text.value) !== true) return void halfTyped.add(me)

  halfTyped.delete(me)
  model.value = parsed(text.value)
}

const me = Symbol()
onUnmounted(() => halfTyped.delete(me))
</script>
