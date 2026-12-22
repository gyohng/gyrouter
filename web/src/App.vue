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
</script>
