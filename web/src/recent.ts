import type { RouteLocationNormalized } from 'vue-router'

// The query that names what a page has open.
const NAMED: Record<string, string> = {
  '/models': 'model',
  '/credentials': 'id',
  '/policies': 'id',
  '/chat': 'id',
}

const KEPT = 'recent'

// The last few things opened, the newest first, as the addresses that open them.
export function recent(): string[] {
  return JSON.parse(localStorage.getItem(KEPT) ?? '[]')
}

export function opened({ path, query }: RouteLocationNormalized) {
  const name = NAMED[path],
    id = name && query[name]

  return typeof id === 'string' ? `${path}?${name}=${encodeURIComponent(id)}` : ''
}

export function remember(route: RouteLocationNormalized) {
  const to = opened(route)
  if (!to) return

  const others = recent().filter(r => r !== to)
  localStorage.setItem(KEPT, JSON.stringify([to, ...others].slice(0, 7)))
}
