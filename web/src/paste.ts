import { onMounted, onUnmounted, ref } from 'vue'
import { fromURL, isHost, isKey, keyOf, keysIn } from '@/presets'

// A key or a URL pasted onto a page, for the new credential it begins.
export const pasted = ref('')

// The model a pasted example asks for, which the first import begins with.
export const wanted = ref('')

// The accounts of a pasted .env whose models are still to be imported.
export const waiting = ref<string[]>([])

// A config dropped on the first page, for Settings to bring in.
export const brought = ref<File>()

// useDrop takes the files dropped anywhere on the page while it is open and has a use for them.
export function useDrop(take: (files: File[]) => void, isWanted = () => true) {
  function over(e: DragEvent) {
    if (isWanted() && e.dataTransfer?.types.includes('Files')) e.preventDefault()
  }

  function drop(e: DragEvent) {
    const files = [...e.dataTransfer!.files]
    if (!isWanted() || !files.length) return

    e.preventDefault()
    take(files)
  }

  onMounted(() => {
    document.addEventListener('dragover', over)
    document.addEventListener('drop', drop)
  })
  onUnmounted(() => {
    document.removeEventListener('dragover', over)
    document.removeEventListener('drop', drop)
  })
}

// usePaste listens for one while the page is open and has a use for it. What is pasted into a
// field or a dialog is for that alone.
export function usePaste(begin: () => void, isWanted = () => true) {
  function paste(e: ClipboardEvent) {
    if (!isWanted()) return

    const isTaken = (e.target as Element).closest('input, textarea, [contenteditable]')
    if (isTaken || document.querySelector('.q-dialog')) return

    const text = e.clipboardData?.getData('text').trim() ?? ''
    const isKnown = keysIn(text).length || fromURL(text) || isKey(keyOf(text)) || isHost(text)
    if (!isKnown) return

    e.preventDefault() // or it goes into the field that is about to have the focus
    pasted.value = text
    begin()
  }

  onMounted(() => document.addEventListener('paste', paste))
  onUnmounted(() => document.removeEventListener('paste', paste))
}
