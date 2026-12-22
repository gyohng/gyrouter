import { reactive } from 'vue'
import { api } from '@/api/http'
import { hangUp, listen, type Hello } from '@/api/live'
import { arrive, startOver } from '@/stores/arrivals'
import { config, loadConfig } from '@/stores/config'
import { told } from '@/stores/quota'
import { signInEnded } from '@/stores/signin'
import { loadState, moved, state } from '@/stores/state'

export const shell = reactive({
  drawer: false, // the navigation is open, where it is a drawer
  isOld: false, // the server has other pages by now than this tab
})

// Where to go once signed in: the page asked for without a session.
export const asked = { page: '/' }

// enter loads what every page shows and starts listening. It throws when nobody is signed
// in, which is how a session is checked.
export async function enter() {
  await Promise.all([loadConfig(), loadState()])

  const changed = (now: Partial<typeof state>) => void Object.assign(state, now)
  const on = { hello: greeted, requests: arrive, running: moved, state: changed }
  const saved = () => void loadConfig()
  const last = () => state.logged,
    lost = () => (state.live = false)

  listen({ on: { ...on, quota: told, config: saved, signin: signInEnded }, last, lost })
}

let isBack = false // the connection was lost, and made again

function greeted({ state: now, missed, isStale }: Hello) {
  if (now.started !== state.started) void compare()
  if (isBack) void loadConfig()
  isBack = true

  const { logged = 0, ...rest } = now
  Object.assign(state, rest, { live: true })
  if (isStale) startOver(logged)
  else arrive(missed)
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
  isBack = false
  await api('/logout', {})

  config.loaded = false
  state.started = 0
}
