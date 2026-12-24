import { computed, reactive } from 'vue'
import { Screen } from 'quasar'
import { api, onEnded } from '@/api/http'
import { check, hangUp, listen, type Hello } from '@/api/live'
import { askedPassword } from '@/attempt'
import { arrive, readAgain, startOver } from '@/stores/arrivals'
import { config, loadConfig } from '@/stores/config'
import { told } from '@/stores/quota'
import { signInEnded } from '@/stores/signin'
import { loadState, moved, state } from '@/stores/state'

// The rail needs more room than a phone has, on its side too. A tablet is as low as one while its
// keyboard is open, and keeps the rail.
export const hasDrawer = computed(
  () => Screen.width <= 760 || (Screen.height <= 480 && Screen.width < 1000)
)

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
  const saved = () => void loadConfig(),
    chatted = () => void state.chatted++
  const last = () => state.logged

  listen({
    on: { ...on, quota: told, config: saved, chats: chatted, signin: signInEnded },
    last,
    lost,
  })
}

let isBack = false, // the connection was lost, and made again
  isDeclined = false // the password was asked for, and not given

// lost is told of each failed connection, but not why it failed. After the first, any call
// tells whether the session has ended, and then asks for the password.
function lost() {
  if (!state.live && !renewing && !isDeclined) void api('/state').catch(() => {})
  state.live = false
}

function greeted({ state: now, quota, missed, isStale }: Hello) {
  if (now.started !== state.started) void compare()
  if (isBack) void loadConfig()
  isBack = true
  isDeclined = false

  const { logged = 0, ...rest } = now
  Object.assign(state, rest, { live: true })
  told(quota)
  if (isStale) startOver(logged)
  else arrive(missed)
  readAgain()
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

// A session that ends under an open page, as when the password is changed elsewhere, is renewed
// there and then: what is being edited would be lost on the way to the sign-in page.
async function renew() {
  let message = 'Your session has ended. Enter the password to go on where you are.'

  for (;;) {
    const password = await askedPassword(message)
    if (password === undefined) {
      isDeclined = true
      return false
    }

    try {
      await api('/login', { password })
      check()
      return true
    } catch (e) {
      const said = (e as Error).message
      message = said[0]!.toUpperCase() + said.slice(1)
    }
  }
}

// However much is asked for at once, the password is asked for once.
let renewing: Promise<boolean> | undefined

onEnded(async () => {
  if (!config.loaded) return false // no page is open yet: the sign-in page asks

  renewing ??= renew().finally(() => (renewing = undefined))
  return renewing
})

export async function signOut() {
  await api('/logout', {})
  hangUp()
  isBack = false

  config.loaded = false
  state.started = 0
}
