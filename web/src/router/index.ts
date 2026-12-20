import { defineRouter } from '#q-app'
import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'

const routes: RouteRecordRaw[] = [
  { path: '/', component: () => import('@/pages/EndpointPage.vue') },
  { path: '/:rest(.*)*', redirect: '/' },
]

export default defineRouter(() => createRouter({ history: createWebHistory(), routes }))
