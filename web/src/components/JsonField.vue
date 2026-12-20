<template lang="pug">
q-input.mono(
  :model-value="text"
  :rules="[problem]"
  type="textarea"
  placeholder="a JSON object"
  hide-bottom-space
  autogrow
  outlined
  dense
  @update:model-value="take"
)
</template>

<script setup lang="ts">
import { ref } from 'vue'

// A JSON object typed as text; an empty field is no object at all. What was typed reaches
// the model only while it parses, and the rule keeps a form from being saved while it
// does not.
const model = defineModel<Record<string, unknown>>()
const text = ref(model.value ? JSON.stringify(model.value, null, 2) : '')

function parsed(s: string) {
  if (!s.trim()) return undefined

  const v: unknown = JSON.parse(s)
  if (typeof v !== 'object' || v === null || Array.isArray(v)) throw new Error('not an object')

  return v as Record<string, unknown>
}

function problem(s: string) {
  try {
    parsed(s)
    return true
  } catch (e) {
    return `This has to be a JSON object: ${(e as Error).message}`
  }
}

function take(v: string | number | null) {
  text.value = String(v ?? '')
  if (problem(text.value) === true) model.value = parsed(text.value)
}
</script>
