type Handlers = {
  open: () => void
  lost: () => void
  state: () => void
  request: (e: MessageEvent<string>) => void
  running: (e: MessageEvent<string>) => void
  signin: (e: MessageEvent<string>) => void
  tailscale: (e: MessageEvent<string>) => void
}

let source: EventSource | undefined, retry: ReturnType<typeof setTimeout>

// listen opens the one live connection. The browser reconnects by itself, and says so
// through open each time it does. Answered by an error, as a proxy does while the server is
// away, it gives up instead, and is made to try again.
export function listen(on: Handlers) {
  source = new EventSource('/api/events')
  source.onopen = on.open
  source.onerror = () => {
    on.lost()
    if (source?.readyState === EventSource.CLOSED) retry = setTimeout(() => listen(on), 3000)
  }
  source.addEventListener('state', on.state)
  source.addEventListener('request', on.request)
  source.addEventListener('running', on.running)
  source.addEventListener('signin', on.signin)
  source.addEventListener('tailscale', on.tailscale)
}

export function hangUp() {
  clearTimeout(retry)
  source?.close()
  source = undefined
}
