import { Notify } from 'quasar'
import { attempt, confirmed } from '@/attempt'
import { undo } from '@/stores/config'

let last = 0 // when something was last deleted

// erase deletes, asking first only where there is more to tell of than what was clicked, and
// offers to take it back. It answers whether it is gone.
export async function erase(what: string, action: () => Promise<unknown>, toll: string) {
  // The next one opens with its button under the cursor: a double click is not meant for it.
  if (Date.now() - last < 1000) return false
  if (toll && !(await confirmed(`Delete ${what}?${toll}`, 'Delete'))) return false
  if (!(await attempt(action))) return false
  last = Date.now()

  tell(`${what} deleted`, `${what} restored`)

  return true
}

// tell says what was done, with a button to take it back.
export function tell(message: string, undone: string) {
  const handler = () => void attempt(undo, undone)
  const actions = [{ label: 'Undo', color: 'white', handler }]
  Notify.create({ message, timeout: 10_000, multiLine: message.length > 60, actions })
}
