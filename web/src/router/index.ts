import { defineRouter } from '#q-app'
import { nextTick } from 'vue'
import {
  createRouter,
  createWebHistory,
  isNavigationFailure,
  NavigationFailureType,
  type RouteRecordRaw,
} from 'vue-router'
import { Notify } from 'quasar'
import { AWAY, Refused } from '@/api/http'
import { attempt } from '@/attempt'
import { remember } from '@/recent'
import { chats, loadChats } from '@/stores/chat'
import { config } from '@/stores/config'
import { asked, enter, hasDrawer, shell } from '@/stores/session'
import { mayLeave } from '@/unsaved'

// A new chat takes its model from the list, so the first visit waits for it. Without it the page
// opens all the same, and says why.
async function listChats() {
  const listed = attempt(loadChats)
  if (!chats.list.length) await listed
}

const routes: RouteRecordRaw[] = [
  { path: '/login', component: () => import('@/pages/LoginPage.vue') },
  {
    path: '/',
    component: () => import('@/layouts/MainLayout.vue'),
    children: [
      { path: '', component: () => import('@/pages/EndpointPage.vue') },
      { path: 'models', component: () => import('@/pages/ModelsPage.vue') },
      { path: 'credentials', component: () => import('@/pages/CredentialsPage.vue') },
      { path: 'policies', component: () => import('@/pages/PoliciesPage.vue') },
      { path: 'chat', component: () => import('@/pages/ChatPage.vue'), beforeEnter: listChats },
      { path: 'log', component: () => import('@/pages/LogPage.vue') },
      { path: 'analytics', component: () => import('@/pages/AnalyticsPage.vue') },
      { path: 'quota', component: () => import('@/pages/QuotaPage.vue') },
      { path: 'settings', component: () => import('@/pages/SettingsPage.vue') },
      { path: 'about', component: () => import('@/pages/AboutPage.vue') },
    ],
  },
  { path: '/:rest(.*)*', redirect: '/' },
]

let heading = '/' // the page last asked for

// A tab opened before an upgrade asks for pages the server no longer has, and loads the one
// asked for anew — once: a second failure within seconds is told, and so is a server that is
// away, as there would be nothing to load.
window.addEventListener('vite:preloadError', () => void renew())

// Vite asks for a stylesheet once, and a page would stay without one that failed: a copy of its
// link asks again, until it is there.
function restyle({ target }: Event) {
  if (!(target instanceof HTMLLinkElement) || target.rel !== 'stylesheet') return
  setTimeout(() => target.replaceWith(target.cloneNode()), 2000)
}

window.addEventListener('error', restyle, true)

async function renew() {
  const isTried = Date.now() - Number(sessionStorage.getItem('reloaded')) < 10_000
  const isUp = await fetch('/').then(
    res => res.ok,
    () => false
  )

  if (isTried || !isUp || isTalking()) {
    const upgraded =
      'gyrouter was upgraded. Finish what is open in Chat, then open this page again.'
    const message = isUp && isTalking() ? upgraded : AWAY
    Notify.create({ type: 'negative', position: 'top', message })
    return
  }

  // Safari takes a file that once failed to load for missing, even in a page loaded anew, until
  // it is fetched.
  const files = document.querySelectorAll<HTMLLinkElement>('link[href*="/assets/"]')
  await Promise.allSettled([...files].map(f => fetch(f.href)))

  sessionStorage.setItem('reloaded', String(Date.now()))
  window.location.assign(heading)
}

// An answer on its way would be lost if the app was loaded anew.
function isTalking() {
  return chats.running.size > 0
}

// A dialog that is in the address closes by that, and one on its way out is closed.
const OPEN = '.q-dialog:not(.routed) .q-dialog__inner:not([class*="-leave-"])'

function closeTop() {
  if (!document.querySelector(OPEN)) {
    const isOver = shell.drawer && hasDrawer.value
    if (isOver) shell.drawer = false

    return isOver
  }

  // Quasar closes the topmost on Esc, and has no other call for it.
  for (const type of ['keydown', 'keyup']) {
    window.dispatchEvent(new KeyboardEvent(type, { key: 'Escape', keyCode: 27 }))
  }

  return true
}

// Answers whether somebody is signed in. That is asked until the server is there to say.
async function isSignedIn() {
  let close: (() => void) | undefined

  for (;;) {
    try {
      await enter()
      close?.()
      return true
    } catch (e) {
      if (e instanceof Refused && e.status === 401) {
        close?.()
        return false
      }

      const away = 'gyrouter is not answering. The page opens once it does.'
      const message = e instanceof Refused ? e.message : away
      close ??= Notify.create({ type: 'negative', position: 'top', message, timeout: 0 })
      await new Promise(done => setTimeout(done, 2000))
    }
  }
}

export default defineRouter(() => {
  const history = createWebHistory(),
    router = createRouter({ history, routes })

  // Back closes what is open over the page, and only then goes back.
  let isBack = false
  history.listen((_to, _from, { delta }) => (isBack = delta < 0))

  router.beforeEach(() => {
    const isClosed = isBack && closeTop()
    isBack = false
    return !isClosed
  })

  router.beforeEach(mayLeave)
  router.beforeEach(async (to, from) => {
    heading = to.fullPath

    // After an upgrade the next page is loaded anew.
    if (shell.isOld && to.path !== from.path && !isTalking()) {
      window.location.assign(heading)
      return false
    }

    if (to.path === '/login' || config.loaded || (await isSignedIn())) return true

    asked.page = to.fullPath
    return '/login'
  })

  router.afterEach(async (to, from, failure) => {
    // Going again to where one is counts as a failure, but may be a way back to that part.
    if (failure && !isNavigationFailure(failure, NavigationFailureType.duplicated)) return

    remember(to)

    // On a phone the page scrolls, and the next one would open as far down. Back and a reload keep
    // their place.
    const isNew = from.matched.length && to.path !== from.path && !window.history.state.forward
    if (isNew) scrollTo(0, 0)

    if (!to.hash) return

    // A hash names a part of the page. The focus goes to the part and not to what is in it: the
    // Enter that led here is still to be let go, and would flip a switch.
    await nextTick()
    const part = document.getElementById(to.hash.slice(1))
    if (!part) return

    part.tabIndex = -1
    part.focus()

    // What is above it may only now be taking its height.
    requestAnimationFrame(() => part.scrollIntoView({ block: 'center' }))
  })

  return router
})
