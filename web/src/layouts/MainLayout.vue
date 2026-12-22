<template lang="pug">
q-layout(view="lHh LpR lFf")
  q-drawer(v-model="shell.drawer" show-if-above :breakpoint="760" :width="isPhone ? 288 : 72")
    nav.nav(aria-label="Pages")
      router-link.mark(to="/" aria-label="gyrouter")
        GyroMark(:size="24")
        span.wordmark gyrouter

      router-link(v-for="p in pages" :key="p.to" :to="p.to")
        q-icon(:name="p.icon")
        | {{ p.label }}

      a.jump(title="⌘K" @click="isJumping = true")
        q-icon(:name="sym.symOutlinedSearch")
        | Jump
      CoolingMenu
      .live
        i.st(:class="state.live ? 'healthy' : 'out'")
        | {{ state.live ? 'Live' : 'Offline' }}
      a(href="/login" @click.prevent="leave")
        q-icon(:name="sym.symOutlinedLogout")
        | Sign out

  q-page-container
    router-view

  JumpDialog(v-if="isJumping" :pages="pages" @done="isJumping = false")
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Screen } from 'quasar'
import * as sym from '@quasar/extras/material-symbols-outlined'
import CoolingMenu from '@/components/CoolingMenu.vue'
import GyroMark from '@/components/GyroMark.vue'
import JumpDialog from '@/components/JumpDialog.vue'
import { shell, signOut } from '@/stores/session'
import { state } from '@/stores/state'
import { mayLeave } from '@/unsaved'

const router = useRouter()

const pages = [
  { to: '/', label: 'Endpoint', icon: sym.symOutlinedLan },
  { to: '/models', label: 'Models', icon: sym.symOutlinedDeployedCode },
  { to: '/credentials', label: 'Credentials', icon: sym.symOutlinedIdCard },
  { to: '/policies', label: 'Policies', icon: sym.symOutlinedAltRoute },
  { to: '/chat', label: 'Chat', icon: sym.symOutlinedForum },
  { to: '/log', label: 'Log', icon: sym.symOutlinedReceiptLong },
  { to: '/analytics', label: 'Analytics', icon: sym.symOutlinedBarChart },
  { to: '/quota', label: 'Quota', icon: sym.symOutlinedSpeed },
  { to: '/settings', label: 'Settings', icon: sym.symOutlinedSettings },
]

const isPhone = computed(() => Screen.width <= 760),
  isJumping = ref(false)

// ⌘K jumps anywhere; ⌘S saves what is open, a dialog before the page; / goes to the page's
// search, or jumps where it has none. Ctrl stands in for ⌘ off a Mac.
function shortcut(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key === 'k') {
    e.preventDefault()
    isJumping.value = !isJumping.value
    return
  }

  if ((e.metaKey || e.ctrlKey) && e.key === 's') {
    e.preventDefault()

    const submit = (within: string) =>
      document.querySelector<HTMLButtonElement>(`${within} [type=submit]`)

    const save = submit('.q-dialog') ?? submit('.q-page')
    save?.click()
    return
  }

  const isTyping = e.target instanceof Element && e.target.closest('input, textarea')
  if (e.key !== '/' || isTyping || document.querySelector('.q-dialog')) return

  const search = document.querySelector<HTMLInputElement>(
    '.q-page input[placeholder^="Find"], .q-page input[placeholder="Search"]'
  )

  e.preventDefault()
  if (search) search.focus()
  else isJumping.value = true
}

onMounted(() => window.addEventListener('keydown', shortcut))
onUnmounted(() => window.removeEventListener('keydown', shortcut))

async function leave() {
  if (!(await mayLeave())) return

  await signOut()
  await router.push('/login')
}
</script>

<style lang="sass" scoped>
.q-drawer-container :deep(.q-drawer)
  background: linear-gradient(var(--paper), var(--well))
  border-right: 1px solid var(--line)

// a rail of labelled icons
.nav
  display: flex
  flex-direction: column
  align-items: center
  gap: 2px
  height: 100%
  padding-bottom: 8px

  a, .live
    display: flex
    flex-direction: column
    align-items: center
    gap: 3px
    width: 64px
    padding: 7px 0 6px
    border-radius: 10px
    color: var(--ink-3)
    font: 500 11px/14px var(--sans)

  a:hover
    color: var(--ink)

  a[aria-current]
    background: var(--white)
    box-shadow: 0 0 0 1px var(--line), var(--lift)
    color: var(--ink)
    font-weight: 600

    .q-icon
      color: var(--accent)

  .q-icon
    font-size: 20px

  .mark, .mark[aria-current]
    height: 48px
    padding: 0
    justify-content: center
    margin-bottom: 6px
    background: none
    box-shadow: none
    color: var(--ink)

    .wordmark
      display: none

  .jump
    margin-top: auto

  .jump, .cooling
    cursor: pointer

  .live
    gap: 7px
    padding-top: 10px

// a low window still has room for all of them
@media (max-height: 760px)
  .nav
    a, .live
      padding-block: 4px 3px

    .mark
      flex: none
      height: 40px
      margin-bottom: 0

// the same, as a drawer
.q-drawer--mobile .nav
  align-items: stretch
  padding: 0 8px 12px

  a, .live
    flex-direction: row
    gap: 14px
    width: auto
    height: 44px
    padding: 0 12px
    font: 500 14px/20px var(--sans)
    color: var(--ink-2)

  .mark
    gap: 10px
    height: 52px
    justify-content: flex-start

    .wordmark
      display: inline

  .live
    gap: 12px
    font-size: 12px
    color: var(--ink-3)
</style>
