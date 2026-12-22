import { computed, onUnmounted, reactive, shallowRef } from 'vue'
import { confirmed } from '@/attempt'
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

// markSaved takes the form as it stands for what is saved.
export function markSaved() {
  saved.value = form.value && clone(form.value)
}

// mayLeave asks before unsaved changes are lost.
export async function mayLeave() {
  if (!changes.value.length) return true

  const lost = count(changes.value.length, 'unsaved change')
  if (!(await confirmed(`Leave and lose ${lost}?`, 'Discard'))) return false

  markSaved()
  return true
}

window.addEventListener('beforeunload', e => {
  if (changes.value.length) e.preventDefault()
})
