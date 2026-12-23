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
// correct. A field for prose says so by an autocapitalize of its own.
window.addEventListener('focusin', ({ target }) => {
  if (!(target instanceof HTMLElement) || !target.matches('input, textarea')) return
  if (target.hasAttribute('autocapitalize')) return

  target.setAttribute('autocapitalize', 'none')
  target.setAttribute('autocorrect', 'off')
  target.spellcheck = false
})
</script>
