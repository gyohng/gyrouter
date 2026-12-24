import type { Request } from '@/stores/log'
import type { Reading } from '@/stores/quota'
import type { Running, state } from '@/stores/state'

// What the server says of itself on each connection: how things are, and the requests logged
// since the last one this page knew of. After too many of them it is stale.
export type Hello = {
  state: Partial<typeof state>
  quota: Record<string, Reading> // by tracker, as last read
  missed: Request[]
  isStale: boolean
}

// What it says from then on, as it happens.
type Handlers = {
  hello: (h: Hello) => void
  requests: (logged: Request[]) => void
  running: (r: Running) => void
  state: (changed: Partial<typeof state>) => void
  quota: (readings: Record<string, Reading>) => void
  config: () => void // it was saved, by this page or another
  chats: () => void // so was one of them, or deleted
  signin: (ended: { credential: string; error: string }) => void
}

type Line = { on: Handlers; last: () => number; lost: () => void }

const TOGETHER = 250, // ms
  QUIET = 35_000, // ms; the server says something every fifteen seconds
  LONGEST = 10_000 // between two tries

let line: Line | undefined,
  socket: WebSocket | undefined,
  heard = 0,
  wait = 0,
  retry = 0

// listen keeps one connection open for as long as the page is signed in. last is the request
// this page knows of last: a connection made again starts from there.
export function listen(to: Line) {
  line = to
  connect()
}

export function hangUp() {
  line = undefined
  drop()
}

function drop() {
  clearTimeout(retry)
  const was = socket
  socket = undefined
  was?.close()
}

function connect() {
  drop()
  if (!line) return

  const { on, last, lost } = line
  const s = new WebSocket(`${location.origin.replace('http', 'ws')}/api/live?after=${last()}`)
  socket = s
  heard = Date.now()

  // What comes close together is taken in together: a busy server says hundreds of things a
  // second, and the page is drawn anew after each.
  let said: string[] = []

  const takeIn = () => {
    const all = said
    said = []
    if (socket !== s) return

    for (const one of all) {
      const { event, data } = JSON.parse(one) as { event: string; data: never }
      if (event in on) on[event as keyof Handlers](data)
    }
  }

  s.onmessage = (e: MessageEvent<string>) => {
    if (socket !== s) return
    heard = Date.now()
    wait = 0

    if (said.push(e.data) === 1) setTimeout(takeIn, TOGETHER)
  }

  s.onclose = () => {
    if (socket !== s) return
    drop()
    lost()

    wait = Math.min(wait * 2 || 500, LONGEST)
    retry = window.setTimeout(connect, wait)
  }
}

// A machine that slept, or changed networks, may never hear that its connection is gone.
export function check() {
  if (!line || (socket && Date.now() - heard < QUIET)) return
  if (socket) line.lost()
  connect()
}

setInterval(() => socket && check(), 5000)
addEventListener('online', check)
document.addEventListener('visibilitychange', () => document.hidden || check())
