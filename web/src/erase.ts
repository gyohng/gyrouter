import { watch } from 'vue'
import { Notify } from 'quasar'
import { attempt, confirmed } from '@/attempt'
import { chord } from '@/chord'
import { finals } from '@/stores/config'

// Back is the way back from what was done.
export type Back = () => Promise<void>

let last = 0 // when something was last deleted

let until = 0 // when the last Undo on the screen goes

// What presses each Undo there is on the screen, the newest last.
export const undos: (() => unknown)[] = []

// erase deletes, asking first only where there is more to tell of than what was clicked, and
// offers to take it back. It answers whether it is gone.
export async function erase(
  what: string,
  action: () => Promise<Back>,
  told: string | (() => Promise<string>)
) {
  // The next one opens with its button under the cursor: a double click is not meant for it.
  if (Date.now() - last < 500) return false
  last = Infinity // until it is done

  const toll = typeof told === 'string' ? told : await told()
  if (toll && !(await confirmed(`Delete ${what}?${toll}`, 'Delete'))) {
    last = 0
    return false
  }

  const isDone = await undoably(action, `${what} deleted`, `${what} restored`)
  last = Date.now()

  return isDone
}

// undoably does something and says so, with a button to take it back.
export async function undoably(
  action: () => Promise<Back>,
  done: string | (() => string),
  undone: string
) {
  let back!: Back
  const isDone = await attempt(async () => {
    back = await action()
  })
  if (isDone) tell(typeof done === 'string' ? done : done(), undone, back)

  return isDone
}

export function tell(message: string, undone: string, back: Back, timeout = 10_000) {
  // An older Undo waits for the newer ones, so they stay for as long.
  timeout = Math.max(timeout, until - Date.now())
  until = Date.now() + timeout

  // It stays until it is undone: what is refused now can go through once a later one is.
  const undo = {
      label: 'Undo',
      color: 'white',
      title: chord('Z'),
      noDismiss: true,
      handler: press,
    },
    close = { label: 'Close', color: 'white' } // puts away one that would stay for long
  const actions = timeout > 10_000 ? [undo, close] : [undo]
  const look = { timeout, multiLine: message.length > 60, group: false } // two alike are two

  const dismiss = Notify.create({ message, ...look, actions, onDismiss })
  const unwatch = watch(finals, () => dismiss())

  function onDismiss() {
    unwatch()
    undos.splice(undos.indexOf(press), 1)
    if (!undos.length) until = 0
  }

  let isGoing = false

  async function press() {
    if (isGoing) return
    isGoing = true

    if (await attempt(back, undone)) dismiss()
    isGoing = false
  }
  undos.push(press)
}
