<template lang="pug">
q-input.num(
  :model-value="text"
  inputmode="decimal"
  placeholder="0"
  outlined
  dense
  @update:model-value="take"
)
</template>

<script setup lang="ts">
import { ref } from 'vue'

// A number typed as text. An empty field is zero, which everywhere here means "not set".
// The text is the field's own from then on: a form is made anew for each thing it edits.
const model = defineModel<number>()
const text = ref(model.value ? String(model.value) : '')

function take(v: string | number | null) {
  text.value = String(v ?? '')
  model.value = Number(text.value) || 0
}
</script>
