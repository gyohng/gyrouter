import { Notify } from 'quasar'
import { undoably } from '@/erase'
import { count } from '@/format'
import { asks, config, credentialName, retarget, type Target } from '@/stores/config'

// offerSwap is for when a provider's model gives way to a newer one: a model here was just
// saved with another upstream name, and those that still ask for the old one can follow.
export function offerSwap(before: Target[], after: Target[]) {
  const without = (list: Target[], others: Target[]) =>
    list.filter(t => !others.some(o => o.credential === t.credential && o.model === t.model))

  const [old, ...more] = without(before, after),
    [now, ...added] = without(after, before)

  if (more.length || added.length || !old?.model || !now?.model) return
  if (old.credential !== now.credential) return

  const credential = old.credential!,
    from = old.model,
    to = now.model
  const others = config.models.filter(m => asks(m, credential, from) && !asks(m, credential, to))
  if (!others.length) return

  const said = count(others.length, 'more model'),
    done = `${said} on ${to}`

  const handler = () => void undoably(() => retarget(credential, from, to), done, `Back on ${from}`)

  Notify.create({
    message: `${said} ${others.length === 1 ? 'asks' : 'ask'} ${credentialName(credential)} for ${from}`,
    timeout: 15_000,
    multiLine: true,
    actions: [{ label: `Change to ${to}`, color: 'white', handler }],
  })
}
