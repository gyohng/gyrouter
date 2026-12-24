<template lang="pug">
q-layout(view="lHh LpR lFf")
  q-drawer(
    v-model="shell.drawer"
    show-if-above
    :behavior="hasDrawer ? 'mobile' : 'desktop'"
    :width="hasDrawer ? 288 : 72"
  )
    nav.nav(aria-label="Pages" @click="shut")
      router-link.mark(to="/" aria-label="gyrouter")
        GyroMark(:size="24")
        span.wordmark gyrouter

      router-link(v-for="p in pages" :key="p.to" :to="p.to")
        q-icon(:name="p.icon")
        | {{ p.label }}

      a.jump(
        role="button"
        tabindex="0"
        :title="chord('K')"
        @click="isJumping = true"
        @keydown.enter="isJumping = true"
      )
        q-icon(:name="sym.symOutlinedSearch")
        | Jump
      CoolingMenu
      a.live(href="/log" title="The log" @click.exact.prevent="router.push('/log')")
        i.st(:class="pulse.glyph")
        | {{ pulse.label }}
      a(href="/login" @click.prevent="leave")
        q-icon(:name="sym.symOutlinedLogout")
        | Sign out

  q-page-container
    router-view

  JumpDialog(v-if="isJumping" :pages="pages" @done="isJumping = false")
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Notify, Screen } from 'quasar'
import * as sym from '@quasar/extras/material-symbols-outlined'
import { attempt } from '@/attempt'
import CoolingMenu from '@/components/CoolingMenu.vue'
import GyroMark from '@/components/GyroMark.vue'
import JumpDialog from '@/components/JumpDialog.vue'
import { chord } from '@/chord'
import { undos } from '@/erase'
import { hasDrawer, shell, signOut } from '@/stores/session'
import { now, state } from '@/stores/state'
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

const isJumping = ref(false),
  running = ref(0)

// Counted by the second: most answers are over before the eye has caught them.
watch(now, () => (running.value = state.running.length))

// On a phone the buttons are at the top, and a message with its Undo would keep them covered: it
// comes at the bottom. An error is always at the top, where no keyboard is over it.
watch(
  () => Screen.width <= 760,
  isPhone => Notify.setDefaults({ position: isPhone ? 'bottom' : 'top' }),
  { immediate: true }
)

// Safari lays its keyboard over the page, and over a message at the bottom of it.
const seen = window.visualViewport!

function clearKeyboard() {
  const covered = seen.scale > 1.01 ? 0 : Math.max(0, innerHeight - seen.height - seen.offsetTop)
  document.body.style.setProperty('--covered', `${covered}px`)
}

// A page picked closes the drawer, the one already open included; the cooling menu hangs from it.
function shut(e: Event) {
  if (hasDrawer.value && (e.target as Element).closest('a[href]')) shell.drawer = false
}

const pulse = computed(() => {
  if (!state.live) return { glyph: 'out', label: 'Offline' }
  if (running.value) return { glyph: 'busy turning', label: `${running.value} running` }
  return { glyph: 'healthy', label: 'Live' }
})

const SEARCH = '.q-page input[placeholder^="Find"], .q-page input[placeholder="Search"]'

// From the page's search the arrow down goes on into what it found, and Esc clears it.
function leaveSearch(e: KeyboardEvent, search: HTMLInputElement) {
  if (e.key === 'ArrowDown') {
    const items = 'tbody > [tabindex="0"], .tree > [tabindex="0"]'
    e.preventDefault()
    search.closest('.pane')?.querySelector<HTMLElement>(items)?.focus()
  }

  if (e.key === 'Escape' && search.value) {
    search.value = ''
    search.dispatchEvent(new Event('input'))
  }
}

// The Settings save a field as it is left.
function retouch(field: HTMLElement | null) {
  field?.blur()
  field?.focus()
}

// The letter pressed with ⌘ or Ctrl: by the key's place where the layout has no Latin one.
function chorded(e: KeyboardEvent) {
  if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey) return ''
  return (/^[a-z]$/i.test(e.key) ? e.key : e.code.replace('Key', '')).toLowerCase()
}

// ⌘K jumps anywhere; ⌘S saves what is open, a dialog before the page; ⌘Z presses Undo, while
// it is offered; / goes to the page's search, or jumps where it has none. Ctrl stands in for ⌘
// off a Mac.
function shortcut(e: KeyboardEvent) {
  const letter = chorded(e)

  if (letter === 'k') {
    e.preventDefault()
    isJumping.value = !isJumping.value
    return
  }

  if (letter === 's') {
    e.preventDefault()

    const submit = (within: string) =>
      document.querySelector<HTMLButtonElement>(`${within} [type=submit]`)

    const save = submit('.q-dialog') ?? submit('.q-page')
    if (save) save.click()
    else retouch(document.activeElement as HTMLElement | null)
    return
  }

  const field = e.target instanceof Element && e.target.closest('input, textarea')

  // In a field the typing goes first: what it holds, or what was cleared since the last Undo came.
  const undo = undos.at(-1)
  const isTyping = field && ((field as HTMLInputElement).value || typedAt === undo)
  if (letter === 'z' && undo && !isTyping) {
    e.preventDefault()
    undo()
    return
  }

  if (field && field.matches(SEARCH)) return leaveSearch(e, field as HTMLInputElement)

  if (e.key !== '/' || field || document.querySelector('.q-dialog--modal')) return

  const search = document.querySelector<HTMLInputElement>(SEARCH)

  e.preventDefault()
  if (search) search.focus()
  else isJumping.value = true
}

let typedAt: (typeof undos)[number] | undefined // the newest Undo when something was last typed
const typed = () => (typedAt = undos.at(-1))

onMounted(() => {
  window.addEventListener('keydown', shortcut)
  window.addEventListener('input', typed)
  seen.addEventListener('resize', clearKeyboard)
  seen.addEventListener('scroll', clearKeyboard)
})
onUnmounted(() => {
  window.removeEventListener('keydown', shortcut)
  window.removeEventListener('input', typed)
  seen.removeEventListener('resize', clearKeyboard)
  seen.removeEventListener('scroll', clearKeyboard)
})

async function leave() {
  if (!(await mayLeave())) return

  if (await attempt(signOut)) await router.push('/login')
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

  a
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
    a
      padding-block: 4px 3px

    .mark
      flex: none
      height: 40px
      margin-bottom: 0

// and so has one zoomed in on a laptop
@media (max-height: 650px)
  .nav
    gap: 0

    a
      gap: 1px
      padding-block: 3px 2px
      font-size: 10px
      line-height: 12px

    .q-icon
      font-size: 17px

// the same, as a drawer
.q-drawer--mobile .nav
  align-items: stretch
  padding: 0 8px 12px

  a
    flex-direction: row
    gap: 14px
    width: auto
    height: 44px
    padding: 0 12px
    font: 500 14px/20px var(--sans)
    color: var(--ink-2)

  .q-icon
    font-size: 20px

  .mark
    gap: 10px
    height: 52px
    justify-content: flex-start

    .wordmark
      display: inline

  // a glyph takes the width of an icon, for the words to line up
  :deep(.st)
    margin: 0 5px

// on a phone's side, two abreast stay large enough to tap
@media (max-height: 480px)
  .q-drawer--mobile .nav
    display: grid
    grid-template-columns: 1fr 1fr
    align-content: start

    .mark
      grid-column: 1 / -1
</style>
