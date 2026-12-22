import { computed, onUnmounted, reactive, ref, shallowRef } from 'vue'
import { attempt, confirmed } from '@/attempt'
import { diff } from '@/diff'
import { count } from '@/format'
import { clone } from '@/stores/config'

// The form open in an editor and the thing as it was last saved. One is open at a time.
const form = shallowRef<object>(),
  saved = shallowRef<object>()

export const changes = computed(() => (form.value ? diff(saved.value, form.value) : []))

// edit makes a form's own copy of a thing, and watches over it until the form is gone.
export function edit<T extends object>(item: T) {
  const copy = reactive(clone(item))

  form.value = copy
  saved.value = clone(item)

  onUnmounted(() => {
    if (form.value === copy) form.value = undefined
  })

  return copy
}

// A new or a renamed thing has its form made anew once it is saved. Until then the old one is
// held: what was typed into it would be lost.
export const isHeld = ref(false)

// store saves a form's thing by way of send, and answers whether it went through. What is
// typed meanwhile stays unsaved.
export async function store<T extends { id: string }>(
  copy: T,
  was: string,
  send: (sent: T) => Promise<unknown>,
  done: string
) {
  if (isHeld.value) return false

  const sent = clone(copy),
    isRemade = !was || sent.id !== was
  if (isRemade) isHeld.value = true

  const isStored = await attempt(() => send(sent), done)
  if (isRemade) isHeld.value = false

  if (isStored && form.value === copy) saved.value = sent
  return isStored
}

// discard has the form made anew, from the thing as it was.
export const discards = ref(0)

export function discard() {
  form.value = undefined
  discards.value++
}

// mayLeave asks before unsaved changes are lost.
export async function mayLeave() {
  if (!changes.value.length) return true

  const lost = count(changes.value.length, 'unsaved change')
  if (!(await confirmed(`Leave and lose ${lost}?`, 'Discard'))) return false

  discard()
  return true
}

window.addEventListener('beforeunload', e => {
  if (changes.value.length) e.preventDefault()
})
