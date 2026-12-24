import { computed, onUnmounted, reactive, ref, shallowRef, watch, type Ref } from 'vue'
import { Notify } from 'quasar'
import { attempt, confirmed } from '@/attempt'
import { diff } from '@/diff'
import { tell } from '@/erase'
import { count } from '@/format'
import { clone } from '@/stores/config'

// The form open in an editor and the thing as it was last saved. One is open at a time.
const form = shallowRef<object>(),
  saved = shallowRef<object>()

export const changes = computed(() => (form.value ? diff(saved.value, form.value) : []))

// The fields whose text does not parse yet, and so is no change so far, and the dialogs that
// were typed in.
export const halfTyped = reactive(new Set<symbol>())

// guard has a dialog count among what is unsaved for as long as something in it is.
export function guard(isChanged: Ref<boolean>) {
  const me = Symbol()

  watch(isChanged, is => (is ? halfTyped.add(me) : halfTyped.delete(me)), { flush: 'sync' })
  onUnmounted(() => halfTyped.delete(me))
}

export const unsaved = computed(() => changes.value.length + halfTyped.size)

type Fields = Record<string, unknown>

function isGroup(v: unknown): v is Fields {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

const TWICE = 'This was changed elsewhere too. Saving puts yours in its place.'

// adopt brings a form up to date with a thing that was changed elsewhere, group by group. What
// was edited in the form stays as it is, and is told of where the two differ.
export function adopt(copy: object, was: object, now: object) {
  const [mine, before, after] = [copy, was, now] as [Fields, Fields, Fields]

  for (const f of new Set([...Object.keys(was), ...Object.keys(now)])) {
    if (!diff(before[f], after[f]).length) continue

    if (isGroup(mine[f]) && isGroup(before[f]) && isGroup(after[f]))
      adopt(mine[f], before[f], after[f])
    else if (diff(before[f], mine[f]).length) {
      if (diff(after[f], mine[f]).length) Notify.create({ message: TWICE, timeout: 10_000 })
    } else if (f in after) mine[f] = clone(after[f])
    else delete mine[f]
  }
}

// edit makes a form's own copy of a thing, and watches over it until the form is gone.
export function edit<T extends object>(item: () => T) {
  const copy = reactive(clone(item())) as T

  form.value = copy
  saved.value = clone(item())

  watch(item, (now, was) => {
    if (form.value !== copy || isStoring.value || !diff(was, now).length) return
    adopt(copy, was, now)
    saved.value = clone(now)
  })

  onUnmounted(() => {
    if (form.value === copy) form.value = undefined
  })

  return copy
}

// A new or a renamed thing has its form made anew once it is saved. Until then the old one is
// held: what was typed into it would be lost.
export const isHeld = ref(false)

export const isStoring = ref(false) // what comes back then is the form's own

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

  isStoring.value = true
  const isStored = await attempt(() => send(sent), done)
  isStoring.value = false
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

// toss discards what is open and offers to bring it back.
export function toss() {
  const lost = clone(form.value!),
    was = saved.value

  discard()
  tell('Changes discarded', 'They are back', () => {
    const isOpen = form.value && !diff(was, saved.value).length
    if (!isOpen) return Promise.reject(new Error('Open it again first'))

    Object.assign(form.value!, lost)
    return Promise.resolve()
  })
}

// mayLeave asks before unsaved changes are lost.
export async function mayLeave() {
  if (!unsaved.value) return true

  const lost = count(unsaved.value, 'unsaved change')
  if (!(await confirmed(`Leave and lose ${lost}?`, 'Discard'))) return false

  discard()
  return true
}

window.addEventListener('beforeunload', e => {
  if (unsaved.value) e.preventDefault()
})
