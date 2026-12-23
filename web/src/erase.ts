import { Notify } from 'quasar'
import { attempt, confirmed } from '@/attempt'
import { undo } from '@/stores/config'

type Back = () => Promise<void>

let last = 0 // when something was last deleted

// erase deletes, asking first only where there is more to tell of than what was clicked, and
// offers to take it back. It answers whether it is gone. What is not in the config comes with
// its own way back, as the action's answer.
export async function erase(what: string, action: () => Promise<Back | void>, toll: string) {
  // The next one opens with its button under the cursor: a double click is not meant for it.
  if (Date.now() - last < 1000) return false
  if (toll && !(await confirmed(`Delete ${what}?${toll}`, 'Delete'))) return false

  let back = undo
  last = Infinity // until it is done
  const done = await attempt(async () => {
    back = (await action()) || undo
  })
  last = Date.now()
  if (!done) return false

  tell(`${what} deleted`, `${what} restored`, back)

  return true
}

// tell says what was done, with a button to take it back.
export function tell(message: string, undone: string, back: Back = undo) {
  const handler = () => void attempt(back, undone)
  const actions = [{ label: 'Undo', color: 'white', handler }]
  Notify.create({ message, timeout: 10_000, multiLine: message.length > 60, actions })
}
