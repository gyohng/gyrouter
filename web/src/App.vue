<template lang="pug">
router-view
</template>

<script setup lang="ts">
import { QSelect } from 'quasar'
import { hasDrawer } from '@/stores/session'

// Quasar takes a tablet for a phone, and would open the shortest list as a sheet over the page.
const { behavior } = (QSelect as unknown as { props: { behavior: { default: unknown } } }).props
behavior.default = () => (hasDrawer.value ? 'default' : 'menu')

// Enter, Esc and the arrows are the input method's while a word in Japanese or Chinese is being
// typed. Safari says so of the Enter that ends it by 229 alone.
window.addEventListener(
  'keydown',
  e => {
    if (e.isComposing || e.keyCode === 229) e.stopPropagation()
  },
  { capture: true }
)

// Text dragged over in a row is to be copied: letting go of it does not open the row.
let from = 0
window.addEventListener('pointerdown', e => (from = e.clientX), { capture: true })
window.addEventListener(
  'click',
  e => {
    const isDrag = e.detail > 0 && Math.abs(e.clientX - from) > 4
    const isRow = e.target instanceof Element && e.target.closest('tr')
    if (isDrag && isRow && getSelection()?.type === 'Range') e.stopPropagation()
  },
  { capture: true }
)

// A button that is only an icon tells its name when pointed at, as it is at that moment.
document.addEventListener('pointerover', e => {
  const button = (e.target as Element).closest<HTMLElement>('.q-btn.icon[aria-label]')
  if (!button || button.title) return

  button.title = button.ariaLabel!
  button.addEventListener('pointerleave', () => button.removeAttribute('title'), { once: true })
})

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
