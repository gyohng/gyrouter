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
import { ref, watch } from 'vue'

// A number typed as text. An empty field is zero, which everywhere here means "not set".
// The text is the field's own while it says the number: "1." is on its way to 1.5.
const model = defineModel<number>()
const text = ref(model.value ? String(model.value) : '')

watch(model, n => {
  if (n !== (Number(text.value) || 0)) text.value = n ? String(n) : ''
})

function take(v: string | number | null) {
  text.value = String(v ?? '')
  model.value = Number(text.value) || 0
}
</script>
