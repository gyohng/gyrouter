import type { Directive } from 'vue'

const STEPS: Record<string, (at: number, last: number) => number> = {
  ArrowDown: (at, last) => Math.min(at + 1, last),
  ArrowUp: at => Math.max(at - 1, 0),
  Home: () => 0,
  End: (_, last) => last,
}

const ACROSS: typeof STEPS = { ArrowRight: STEPS.ArrowDown!, ArrowLeft: STEPS.ArrowUp! }

// all but the headings between them
function itemsOf(list: HTMLElement) {
  return [...list.children].filter(i => !i.matches('.q-item__label')) as HTMLElement[]
}

const opened = new WeakMap<HTMLElement, HTMLElement | undefined>() // the item last open in each list

// The list is one stop for Tab: at the item in use, or else the one open now or last. One newly
// open is brought into view, as a link may have opened it.
function settle(list: HTMLElement) {
  const items = itemsOf(list)
  const open = items.find(i => i.matches('.sel, [aria-current]'))
  const last = items.find(i => i === opened.get(list))
  const stop = items.find(i => i === document.activeElement) ?? open ?? last ?? items[0]

  if (open !== opened.get(list)) open?.scrollIntoView({ block: 'nearest' })
  opened.set(list, open)

  for (const i of items) i.tabIndex = i === stop ? 0 : -1
}

function walk(list: HTMLElement, e: KeyboardEvent, isAcross = false) {
  const items = itemsOf(list),
    at = items.indexOf(e.target as HTMLElement)
  if (at < 0) return // in a button of an item's own

  const step = STEPS[e.key] ?? (isAcross ? ACROSS[e.key] : undefined)
  if (!step && e.key !== 'Enter') return

  e.preventDefault()
  if (!step) return items[at]!.click()

  const next = items[step(at, items.length - 1)]!
  next.focus()
  next.scrollIntoView({ block: 'nearest' }) // out from under what sticks to the top
  settle(list)
}

// v-walk on a list whose items are picked by a click: the arrows move in it, and Enter picks.
// Those of v-walk.across lie side by side.
export const vWalk: Directive<HTMLElement, void, 'across'> = {
  mounted(list, { modifiers }) {
    settle(list)
    list.addEventListener('keydown', e => walk(list, e, modifiers.across))
  },
  updated: settle,
}
