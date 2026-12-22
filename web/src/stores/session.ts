import { reactive } from 'vue'
import { api } from '@/api/http'
import { hangUp, listen } from '@/api/events'
import { config, loadConfig } from '@/stores/config'
import { arrived, loadLog, loadRunning, log, moved } from '@/stores/log'
import { signInEnded } from '@/stores/signin'
import { loadState, state, tailscaleChanged } from '@/stores/state'

export const shell = reactive({
  drawer: false, // the navigation is open, where it is a drawer
  isOld: false, // the server has other pages by now than this tab
})

// Where to go once signed in: the page asked for without a session.
export const asked = { page: '/' }

// enter loads what every page shows and starts listening. It throws when nobody is signed
// in, which is how a session is checked.
export async function enter() {
  await loadConfig()
  const lost = () => (state.live = false)
  const changed = () => void loadState()
  const on = { open: opened, lost, state: changed, request: arrived, signin: signInEnded }
  listen({ ...on, running: moved, tailscale: tailscaleChanged })
}

function opened() {
  // A connection that came back: what is on screen may be stale.
  if (state.started) {
    void loadConfig()
    if (log.isOpen && !log.isPaused) void loadLog()
    void compare()
  }

  void loadState()
  void loadRunning()
  state.live = true
}

// compare finds out whether the server was upgraded: its index then names another script.
async function compare() {
  const script = document.querySelector('script[src*="/assets/"]')?.getAttribute('src')
  const res = await fetch('/')
  if (script && res.ok) shell.isOld = !(await res.text()).includes(script)
}

export async function signIn(password: string) {
  await api('/login', { password })
  await enter()
}

export async function signOut() {
  hangUp()
  await api('/logout', {})

  config.loaded = false
  state.started = 0
}
