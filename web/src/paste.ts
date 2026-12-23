import { onMounted, onUnmounted, ref } from 'vue'
import { fromURL, isKey } from '@/presets'

// A key or a URL pasted onto a page, for the new credential it begins.
export const pasted = ref('')

// usePaste listens for one while the page is open. What is pasted into a field or a dialog is
// for that alone.
export function usePaste(begin: () => void) {
  function paste(e: ClipboardEvent) {
    const isTaken = (e.target as Element).closest('input, textarea, [contenteditable]')
    if (isTaken || document.querySelector('.q-dialog')) return

    const text = e.clipboardData?.getData('text').trim() ?? ''
    if (!fromURL(text) && !isKey(text)) return

    e.preventDefault() // or it goes into the field that is about to have the focus
    pasted.value = text
    begin()
  }

  onMounted(() => document.addEventListener('paste', paste))
  onUnmounted(() => document.removeEventListener('paste', paste))
}
