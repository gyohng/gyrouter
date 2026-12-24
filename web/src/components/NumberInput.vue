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
  @change="keep"
  @blur="empty"
)
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'

// A number typed as text. An empty field is zero, which everywhere here means "not set".
// The text is the field's own while it says the number: "1." is on its way to 1.5. One that
// says none leaves the number as it was.
const props = defineProps<{ fraction?: boolean }>() // a price may have one, a count has not
const [model, { lazy }] = defineModel<number, 'lazy'>() // lazy: once it is left
const text = ref(model.value ? String(model.value) : '')

const TIMES: Record<string, number> = { k: 1e3, m: 1e6 }

// "200k" and "1.5M" are numbers too, as they are written everywhere else here, and so are the
// "$0.30" and "200,000" of a price list. Much of the world writes 200.000 and 0,30: a price has a
// comma for its point where it cannot be of thousands.
function count(s: string) {
  return s.trim().replace(/^[1-9]\d{0,2}([.,\s]\d{3})+$/, n => n.replace(/\D/g, ''))
}

function price(s: string) {
  const plain = s.trim().replace(/^\$\s*/, '')
  return plain.replace(/^(0,\d+|\d+,\d{1,2})$/, n => n.replace(',', '.'))
}

function said(s: string) {
  const [, digits, unit] = /^(.*?)\s*([km]?)$/i.exec(props.fraction ? price(s) : count(s))!
  if (!unit) return Number(digits)

  const n = digits ? Number(digits.replace(/^(\d+),(\d{1,2})$/, '$1.$2')) : NaN // 1,5M
  return Math.round(n * TIMES[unit.toLowerCase()]!) // 4.1M is whole
}

function isNumber(s: string) {
  const n = said(s)
  return n >= 0 && n < Infinity && (props.fraction || Number.isInteger(n))
}

function check(s: string) {
  if (isNumber(s)) return true
  return props.fraction ? 'A number: 1000, 0.5, 200k' : 'A whole number: 1000, 200k'
}

watch(model, n => {
  if (n !== (said(text.value) || 0)) text.value = n ? String(n) : ''
})

// A nought left standing would say none where the placeholder says what it means: all, no limit.
function empty() {
  if (said(text.value) === 0) text.value = ''
}

function take(v: string | number | null) {
  text.value = String(v ?? '')
  if (!lazy) keep()
}

function keep() {
  if (isNumber(text.value)) model.value = said(text.value)
}
</script>
