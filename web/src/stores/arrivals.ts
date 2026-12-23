import { ref } from 'vue'
import type { Request } from '@/stores/log'
import { state } from '@/stores/state'

// The requests as they are logged. What a page read of the log is kept up with them, instead
// of being read again.

const KEPT = 1000

let recent: Request[] = []

const followers = new Set<(rows: Request[]) => void>()

// Goes up when too many were missed to be told of, or something could not be read: whoever
// follows reads again.
export const lapse = ref(0)

let isUnread = false // something was asked for while the server was away

// follow calls back with each request logged from now on, until what it returns is called.
export function follow(tell: (rows: Request[]) => void) {
  followers.add(tell)
  return () => void followers.delete(tell)
}

// arrive takes requests that were logged. As a connection is made, some come twice.
export function arrive(rows: Request[]) {
  const fresh = rows.filter(r => r.id > state.logged)
  if (!fresh.length) return

  recent = [...recent, ...fresh].slice(-KEPT)
  state.logged = Math.max(...fresh.map(r => r.id))

  for (const r of fresh) {
    const ended = new Date(r.ts + r.duration)
    if (!r.error) state.answered[`${r.credential}/${r.upstream}`] = ended.toISOString()
  }

  for (const tell of followers) tell(fresh)
}

export function startOver(logged: number) {
  state.logged = logged
  recent = []
  lapse.value++
}

// readAgain asks for what could not be read, now that the server is back.
export function readAgain() {
  if (isUnread) lapse.value++
  isUnread = false
}

// caughtUp reads something of the log as far as this page knows it, and returns that with
// what arrived in the meantime: each request is in one of the two, and once.
export async function caughtUp<T>(read: (until: number) => Promise<T>): Promise<[T, Request[]]> {
  const until = state.logged

  try {
    const got = await read(until || -1) // of an empty log, nothing
    return [got, recent.filter(r => r.id > until)]
  } catch (e) {
    isUnread = true
    throw e
  }
}
