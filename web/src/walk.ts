import type { Directive } from 'vue'

const STEPS: Record<string, (at: number, last: number) => number> = {
  ArrowDown: (at, last) => Math.min(at + 1, last),
  ArrowUp: at => Math.max(at - 1, 0),
  Home: () => 0,
  End: (_, last) => last,
}

function itemsOf(list: HTMLElement) {
  return [...list.children] as HTMLElement[]
}

// The list is one stop for Tab: at the item in use, or else the one that is open.
function settle(list: HTMLElement) {
  const items = itemsOf(list)
  const isOpen = (i: HTMLElement) => i.matches('.sel, [aria-current]')
  const stop = items.find(i => i === document.activeElement) ?? items.find(isOpen) ?? items[0]

  for (const i of items) i.tabIndex = i === stop ? 0 : -1
}

function walk(this: HTMLElement, e: KeyboardEvent) {
  const items = itemsOf(this),
    at = items.indexOf(e.target as HTMLElement)
  if (at < 0) return // in a button of an item's own

  const step = STEPS[e.key]
  if (!step && e.key !== 'Enter') return

  e.preventDefault()
  if (!step) return items[at]!.click()

  items[step(at, items.length - 1)]!.focus()
  settle(this)
}

// v-walk on a list whose items are picked by a click: the arrows move in it, and Enter picks.
export const vWalk: Directive<HTMLElement> = {
  mounted(list) {
    settle(list)
    list.addEventListener('keydown', walk)
  },
  updated: settle,
}
