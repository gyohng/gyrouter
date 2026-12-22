import { defineRouter } from '#q-app'
import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { attempt } from '@/attempt'
import { remember } from '@/recent'
import { loadChats } from '@/stores/chat'
import { config } from '@/stores/config'
import { enter } from '@/stores/session'
import { mayLeave } from '@/unsaved'

// Without its list the page opens all the same, and says why.
async function listChats() {
  await attempt(loadChats)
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
    ],
  },
  { path: '/:rest(.*)*', redirect: '/' },
]

// A tab opened before an upgrade asks for pages the server no longer has, and reloads for the
// new ones — once: a second failure within seconds is left to show.
window.addEventListener('vite:preloadError', () => {
  if (Date.now() - Number(sessionStorage.getItem('reloaded')) < 10_000) return

  sessionStorage.setItem('reloaded', String(Date.now()))
  window.location.reload()
})

export default defineRouter(() => {
  const router = createRouter({ history: createWebHistory(), routes })

  router.beforeEach(mayLeave)
  router.beforeEach(async to => {
    if (to.path === '/login' || config.loaded) return true

    try {
      await enter()
    } catch {
      return '/login'
    }
  })

  router.afterEach((to, _, failure) => {
    if (!failure) remember(to)
  })

  return router
})
