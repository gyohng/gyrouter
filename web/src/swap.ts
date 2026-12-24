import { Notify } from 'quasar'
import { undoably } from '@/erase'
import { count } from '@/format'
import { asks, asksFor, config, credentialName, nameOf, retarget } from '@/stores/config'
import type { Model, Target } from '@/stores/config'

// offerSwap is for when a model gives way to a newer one: a model here was just saved with
// another upstream name, at one account or several, or with another model of this list, and those
// that still ask for the old one can follow.
export function offerSwap(was: Model, now: Model) {
  const without = (list: Target[], others: Target[]) =>
    list.filter(t => !others.some(o => asksFor(o, t.credential ?? '', nameOf(t))))

  const old = without(was.targets, now.targets),
    fresh = without(now.targets, was.targets),
    from = old[0] && nameOf(old[0]),
    to = fresh[0] && nameOf(fresh[0])

  if (!from || !to || old.some(t => nameOf(t) !== from) || fresh.some(t => nameOf(t) !== to)) return

  const accounts = old.map(t => t.credential ?? '')
  if (String(accounts.toSorted()) !== String(fresh.map(t => t.credential ?? '').toSorted())) return

  const isLeft = (m: Model) => accounts.some(id => asks(m, id, from) && !asks(m, id, to))
  const isUse = !accounts[0],
    others = config.models.filter(m => isLeft(m) && !(isUse && m.id === to))
  if (!others.length) return

  const names = accounts.map(credentialName).join(' or '),
    isOne = others.length === 1,
    said = isOne ? others[0]!.id : count(others.length, 'more model'),
    done = `${said} on ${to}`

  const follow = () => retarget(accounts, from, to, was, now),
    handler = () => void undoably(follow, done, `Back on ${from}`)

  Notify.create({
    message: isUse
      ? `${said} ${isOne ? 'uses' : 'use'} ${from}`
      : `${said} ${isOne ? 'asks' : 'ask'} ${names} for ${from}`,
    timeout: 15_000,
    multiLine: true,
    actions: [
      { label: `Change to ${to}`, color: 'white', handler },
      { label: 'Close', color: 'white' },
    ],
  })
}
