import { attempt } from '@/attempt'
import { undoably } from '@/erase'
import { clone, config, credentialOf, isParked, modelOf, save, some } from '@/stores/config'
import type { Credential, Target } from '@/stores/config'
import { reset } from '@/stores/state'

// The models that have every target parked, their own or those of the models they use.
function silent() {
  const isOut = (t: Target): boolean =>
    isParked(t) || (!!t.use && modelOf(t.use)!.targets.every(isOut))

  return config.models.filter(m => m.targets.every(isOut)).map(m => m.id)
}

function set(c: Credential, parked: boolean) {
  return save('credentials', { ...clone(c), parked })
}

let last = 0 // when something was last parked

// park has no model ask an account until it is brought back, and tells which are left with
// nobody else to ask.
export async function park(c: Credential) {
  // In a list the next one moves under the cursor: a double click is not meant for it.
  if (Date.now() - last < 1000) return
  last = Date.now()

  const before = silent()
  let toll = ''

  const send = async () => {
    await set(c, true)
    const left = silent().filter(id => !before.includes(id))
    if (left.length) toll = `, and nobody else answers for ${some(left)}`

    return () => restore(c.id)
  }

  await undoably(send, () => `${c.name} is parked${toll}`, `${c.name} is back`)
}

export function bringBack(c: Credential) {
  return attempt(() => restore(c.id), `${c.name} is back`)
}

// It starts afresh: what failed before it was parked is not held against it.
async function restore(id: string) {
  const c = credentialOf(id)
  if (!c) throw new Error('It was deleted since')

  await set(c, false)
  await reset(id)
}
