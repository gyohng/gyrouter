<template lang="pug">
q-input.num(
  :model-value="text"
  :rules="[check]"
  inputmode="decimal"
  placeholder="0"
  hide-bottom-space
  outlined
  dense
  @update:model-value="take"
)
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'

// A number typed as text. An empty field is zero, which everywhere here means "not set".
// The text is the field's own while it says the number: "1." is on its way to 1.5. One that
// says none leaves the number as it was.
const model = defineModel<number>()
const text = ref(model.value ? String(model.value) : '')

function isNumber(s: string) {
  return Number(s) >= 0 && Number(s) < Infinity
}

function check(s: string) {
  return isNumber(s) || 'A plain number: 1000, 0.5'
}

watch(model, n => {
  if (n !== (Number(text.value) || 0)) text.value = n ? String(n) : ''
})

function take(v: string | number | null) {
  text.value = String(v ?? '')
  if (isNumber(text.value)) model.value = Number(text.value)
}
</script>
