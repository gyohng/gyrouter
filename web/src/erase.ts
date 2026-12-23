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

  const handler = () => void attempt(undo, `${what} restored`)
  const actions = [{ label: 'Undo', color: 'white', handler }]
  Notify.create({ message: `${what} deleted`, timeout: 10_000, actions })

  return true
}
