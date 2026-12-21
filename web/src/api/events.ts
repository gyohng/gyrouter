type Handlers = {
  open: () => void
  lost: () => void
  state: () => void
  request: (e: MessageEvent<string>) => void
  running: (e: MessageEvent<string>) => void
  signin: (e: MessageEvent<string>) => void
  tailscale: (e: MessageEvent<string>) => void
}

let source: EventSource | undefined

// listen opens the one live connection. The browser reconnects by itself, and says so
// through open each time it does.
export function listen(on: Handlers) {
  source = new EventSource('/api/events')
  source.onopen = on.open
  source.onerror = on.lost
  source.addEventListener('state', on.state)
  source.addEventListener('request', on.request)
  source.addEventListener('running', on.running)
  source.addEventListener('signin', on.signin)
  source.addEventListener('tailscale', on.tailscale)
}

export function hangUp() {
  source?.close()
  source = undefined
}
