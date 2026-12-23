import { Notify } from 'quasar'
import { attempt, confirmed } from '@/attempt'

// Back is the way back from what was done.
export type Back = () => Promise<void>

let last = 0 // when something was last deleted

// undoLast presses the newest Undo there is on the screen.
export let undoLast: (() => void) | undefined

// erase deletes, asking first only where there is more to tell of than what was clicked, and
// offers to take it back. It answers whether it is gone.
export async function erase(what: string, action: () => Promise<Back>, toll: string) {
  // The next one opens with its button under the cursor: a double click is not meant for it.
  if (Date.now() - last < 1000) return false
  if (toll && !(await confirmed(`Delete ${what}?${toll}`, 'Delete'))) return false

  last = Infinity // until it is done
  const isDone = await undoably(action, `${what} deleted`, `${what} restored`)
  last = Date.now()

  return isDone
}

// undoably does something and says so, with a button to take it back.
export async function undoably(action: () => Promise<Back>, done: string, undone: string) {
  let back!: Back
  const isDone = await attempt(async () => {
    back = await action()
  })
  if (isDone) tell(done, undone, back)

  return isDone
}

export function tell(message: string, undone: string, back: Back) {
  const handler = () => void attempt(back, undone)
  const actions = [{ label: 'Undo', color: 'white', title: '⌘Z', handler }]
  const multiLine = message.length > 60

  const onDismiss = () => {
    if (undoLast === press) undoLast = undefined
  }
  const dismiss = Notify.create({ message, timeout: 10_000, multiLine, actions, onDismiss })

  function press() {
    dismiss()
    handler()
  }
  undoLast = press
}
