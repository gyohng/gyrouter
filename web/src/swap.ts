import { Notify } from 'quasar'
import { undoably } from '@/erase'
import { count } from '@/format'
import { asks, config, credentialName, retarget, type Model, type Target } from '@/stores/config'

// offerSwap is for when a provider's model gives way to a newer one: a model here was just
// saved with another upstream name, at one account or several, and those that still ask for the
// old one can follow.
export function offerSwap(was: Model, now: Model) {
  const without = (list: Target[], others: Target[]) =>
    list.filter(t => !others.some(o => o.credential === t.credential && o.model === t.model))

  const old = without(was.targets, now.targets),
    fresh = without(now.targets, was.targets),
    from = old[0]?.model,
    to = fresh[0]?.model

  if (!from || !to || old.some(t => t.model !== from) || fresh.some(t => t.model !== to)) return

  const accounts = old.map(t => t.credential!)
  if (String(accounts.toSorted()) !== String(fresh.map(t => t.credential).toSorted())) return

  const isLeft = (m: Model) => accounts.some(id => asks(m, id, from) && !asks(m, id, to))
  const others = config.models.filter(isLeft)
  if (!others.length) return

  const names = accounts.map(credentialName).join(' or '),
    said = count(others.length, 'more model'),
    done = `${said} on ${to}`

  const follow = () => retarget(accounts, from, to, was, now),
    handler = () => void undoably(follow, done, `Back on ${from}`)

  Notify.create({
    message: `${said} ${others.length === 1 ? 'asks' : 'ask'} ${names} for ${from}`,
    timeout: 15_000,
    multiLine: true,
    actions: [
      { label: `Change to ${to}`, color: 'white', handler },
      { label: 'Close', color: 'white' },
    ],
  })
}
