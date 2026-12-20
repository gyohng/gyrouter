import { computed, ref, type Ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Screen } from 'quasar'

// The one of a page's things that is open in its editor: the one the URL names, or one that
// is being made and has not been saved yet.
export function useSelection<T extends { id: string }>(all: () => T[], param: string) {
  const route = useRoute(),
    router = useRouter()

  const draft = ref(null) as Ref<T | null>
  const drafts = ref(0)

  const editing = computed(() => {
    if (draft.value) return draft.value

    // With room for both panes, the first is open to begin with.
    const first = Screen.width > 760 ? all()[0] : undefined
    return all().find(x => x.id === route.query[param]) ?? first
  })

  // What a form is made anew for: another thing, or another draft.
  const key = computed(() => (draft.value ? `new ${drafts.value}` : editing.value?.id))

  function select(id?: string) {
    draft.value = null
    void router.replace({ query: id ? { [param]: id } : {} })
  }

  function start(item: T) {
    draft.value = item
    drafts.value++
  }

  return { editing, key, select, start }
}
