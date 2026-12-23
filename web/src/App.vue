<template lang="pug">
router-view
</template>

<script setup lang="ts">
// Enter, Esc and the arrows are the input method's while a word in Japanese or Chinese is being
// typed. Safari says so of the Enter that ends it by 229 alone.
window.addEventListener(
  'keydown',
  e => {
    if (e.isComposing || e.keyCode === 229) e.stopPropagation()
  },
  { capture: true }
)

// What is typed here is ids, addresses, keys and searches, which a phone would capitalize and
// correct. A field for prose says so by an autocapitalize of its own. Safari picks its keyboard
// before it tells of the focus, so a field is told as it appears.
const NEW_FIELDS = ':is(input, textarea):not([autocapitalize])'

type Field = HTMLInputElement | HTMLTextAreaElement

function plain() {
  for (const field of document.querySelectorAll<Field>(NEW_FIELDS)) {
    field.setAttribute('autocapitalize', 'none')
    field.setAttribute('autocorrect', 'off')
    field.spellcheck = false
    name(field)
  }

  for (const dialog of document.querySelectorAll('[role=dialog]:not([aria-label])')) {
    const said = dialog.querySelector('h1, .q-dialog__message')
    if (said) dialog.ariaLabel = said.textContent
  }
}

// What a screen reader calls a search by: its placeholder, which the empty label that Quasar
// has around every field takes from it.
function name(field: Field) {
  const isNamed = field.ariaLabel || [...(field.labels ?? [])].some(l => l.textContent.trim())
  if (!isNamed && field.placeholder) field.ariaLabel = field.placeholder
}

new MutationObserver(plain).observe(document.body, { childList: true, subtree: true })
</script>
