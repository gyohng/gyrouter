import { computed, nextTick, ref, watch, type Ref } from 'vue'
import { useRoute, useRouter, type LocationQueryRaw, type Router } from 'vue-router'
import { Notify, Screen } from 'quasar'
import type { Back } from '@/erase'
import type { Order } from '@/order'
import { recent } from '@/recent'
import { changes, discards, mayLeave, unsaved } from '@/unsaved'

// The folder open on the Models page, kept for coming back to: null is every folder, '' the
// top level. So are its search and the order of its list.
export const folder = ref<string | null>(null)
export const modelFind = ref('')
export const modelOrder = ref<Order>({ by: '', isUp: true })

// The one of a page's things that is open in its editor: the one the URL names, or one that
// is being made and has not been saved yet. rows are those on show, as they are listed.
export function useSelection<T extends { id: string }>(
  all: () => T[],
  param: string,
  opensFirst = () => Screen.width > 1000,
  rows: () => T[] = all
) {
  const route = useRoute(),
    router = useRouter()

  const draft = ref(null) as Ref<T | null>
  const drafts = ref(0)
  const touched = ref<string>() // the one that was edited last

  let around: string[] = [] // the open one, those listed after it, and then those before

  const editing = computed(() => {
    if (draft.value) return draft.value

    // With room for both panes, the first is open to begin with, and the next in place of one
    // that was deleted. Once edited it stays, though another comes before it or a tablet is
    // turned upright.
    const named = (id: unknown) => all().find(x => x.id === id)
    const next = () => around.map(named).find(Boolean) ?? rows()[0] ?? all()[0]

    return named(route.query[param]) ?? named(touched.value) ?? (opensFirst() ? next() : undefined)
  })

  watch(folder, () => (around = []), { flush: 'sync' }) // which opens its first
  watch(
    () => [rows(), editing.value?.id] as const,
    ([list, open]) => {
      const ids = list.map(x => x.id),
        at = ids.indexOf(open ?? '')
      if (at >= 0) around = [...ids.slice(at), ...ids.slice(0, at).reverse()]
    },
    { immediate: true }
  )

  // On a phone the list and the form take turns on one page: a form begins at its top, and the
  // list is come back to where it was left.
  let left: number | undefined // not known where a form was here first

  watch(
    () => editing.value?.id,
    async (id, was) => {
      if (opensFirst()) return
      if (was === undefined) left = scrollY

      await nextTick()
      if (id !== undefined) return scrollTo(0, 0)

      const row = document.querySelector<HTMLElement>('tr[tabindex="0"]')
      if (left === undefined) row?.scrollIntoView({ block: 'center' })
      else scrollTo(0, left)

      row?.focus({ preventScroll: true })
    }
  )

  // What a form is made anew for: another thing, another draft, or the same as it was saved.
  const key = computed(() => {
    const id = draft.value ? '' : editing.value?.id
    return `${id} ${drafts.value} ${discards.value}`
  })

  // Where a form takes the place of the list, opening it is a step, and Back returns to the list.
  function enter(query: LocationQueryRaw) {
    return editing.value || opensFirst() ? router.replace({ query }) : router.push({ query })
  }

  async function select(id?: string) {
    // The first of a list can be open while the address still has the name it went by.
    const isNamed = [undefined, id].includes(route.query[param] as string | undefined)
    if (!draft.value && isNamed && id === editing.value?.id) return
    if (!(await mayLeave())) return

    // The address first: a dialog the next form opens would close when it changes.
    if (id) await enter({ [param]: id })
    else await leave(router, {})

    draft.value = null
    touched.value = undefined
  }

  // start answers whether it did: what is open may be worth staying with.
  async function start(item: T) {
    if (!(await mayLeave())) return false

    // Without a name in the address, a jump to any other thing changes it, and is noticed. It
    // changes first here too, or it would close what the new form opens.
    await enter(opensFirst() ? {} : { draft: '' })
    draft.value = item
    drafts.value++
    return true
  }

  watch(
    () => route.query[param],
    id => {
      if (id) draft.value = null
      touched.value = undefined

      if (!id || all().some(x => x.id === id)) return

      gone()
      void router.replace({ query: { ...route.query, [param]: undefined } })
    },
    { immediate: true }
  )

  // Come back to by the menu, a page has open what it had last.
  if (opensFirst() && !route.query[param]) {
    const last = recent().find(to => to.startsWith(`${route.path}?`)),
      id = new URLSearchParams(last?.split('?')[1]).get(param)
    if (id && rows().some(x => x.id === id)) touched.value = id
  }

  watch(
    () => 'draft' in route.query,
    isDrafting => {
      if (!isDrafting) draft.value = null
    }
  )

  watch(
    () => changes.value.length > 0,
    isEdited => {
      if (isEdited) touched.value = editing.value?.id
    }
  )

  return { editing, key, select, start }
}

// A name that was given is there to be typed over.
export function typeOver(e: Event) {
  ;(e.target as HTMLInputElement).select()
}

// gone tells of an address that names what was deleted, or goes by another name now.
export function gone() {
  Notify.create({ message: 'That is not here any more' })
}

// leave closes what the address names: by the step back where it was opened from there.
export async function leave(router: Router, query: LocationQueryRaw) {
  if (history.state.back === router.resolve({ query }).fullPath) router.back()
  else await router.replace({ query })
}

// returning has the Undo of a deletion open again what was open, unless something else was
// turned to since. On a phone it is back in the list, which is on show.
export function returning(
  router: Router,
  named: Record<string, string>,
  drop: () => Promise<Back>
) {
  const { path } = router.currentRoute.value,
    [param] = Object.keys(named)

  return async () => {
    const back = await drop()

    return async () => {
      await back()

      const at = router.currentRoute.value,
        isElsewhere = at.path !== path || !!at.query[param!] || unsaved.value > 0
      if (!isElsewhere && Screen.width > 1000) await router.replace({ query: named })
    }
  }
}

// ?new in the address, as the jump list sends it, begins a new one once; another word begins
// something else, and is told what it says. It is dropped first: a dialog closes when the route
// changes.
export function useAsked(begin: (what: string) => void, word = 'new') {
  const route = useRoute(),
    router = useRouter()

  async function asked(isAsked: boolean) {
    if (!isAsked) return

    const what = route.query[word]
    await router.replace({ query: { ...route.query, [word]: undefined } })
    begin((what as string | null) ?? '')
  }

  watch(() => word in route.query, asked, { immediate: true })
}
