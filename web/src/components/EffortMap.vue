<template lang="pug">
.stack
  .effort(:class="{ bare: !isSent }")
    div(v-for="l in LEVELS" :key="l")
      button.chip.big(
        type="button"
        :class="l in efforts ? 'on' : 'off'"
        :aria-pressed="l in efforts"
        @click="toggle(l)"
      ) {{ l }}
      q-input(
        v-if="isSent"
        :model-value="efforts[l] ?? sent(l)"
        :disable="!(l in efforts)"
        :aria-label="`${l} sends`"
        outlined
        dense
        @update:model-value="efforts[l] = String($event)"
      )
    div(v-if="isSent")
      span.label Default
      q-select(
        :model-value="efforts.default ?? ''"
        :options="defaults"
        aria-label="Default"
        hide-dropdown-icon
        emit-value
        map-options
        options-dense
        outlined
        dense
        @update:model-value="setDefault"
      )
  p.hint(v-if="!isTold") {{ explained }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { LEVELS, type Efforts } from '@/stores/config'

// The levels a model takes and the literal each one sends upstream; `default` is what a
// client that says nothing gets.
const efforts = defineModel<Efforts>({ required: true })

// What happens with none picked, where it is not the usual; and whether clients are only told
// of the levels, as a combo's are, whose members send by their own.
const props = defineProps<{ none?: string; isTold?: boolean }>()

const isSent = computed(() => !props.isTold && Object.keys(efforts.value).length > 0)
const listed = computed(() => LEVELS.slice(1).filter(l => l in efforts.value))

const defaults = computed(() => [
  { label: 'unset', value: '' },
  ...LEVELS.filter(l => l in efforts.value).map(l => ({ label: l, value: l })),
])

const explained = computed(() => {
  if (!listed.value.length)
    return `No level is picked: ${props.none ?? 'what a client asks for is passed on as it is'}.`

  const said = 'The default is for a client that names no level; unset leaves it to the upstream.'
  const isAll = LEVELS.every(l => l in efforts.value)

  return isAll ? said : `${said} A level that is off goes out as its grey box says.`
})

// taken is the level an unlisted one resolves to, the way the router picks it: the next
// one up, but not onto the top while there is a lower — the top has to be asked for by name.
function taken(want: string) {
  const all = listed.value
  if (!all.length) return want
  if (want === 'none') return all[0]!

  const at = LEVELS.indexOf(want)
  const below = all.findLast(l => LEVELS.indexOf(l) < at)
  const above = all.find(l => LEVELS.indexOf(l) > at)

  return !above || (above === all.at(-1) && below) ? below! : above
}

function sent(l: string) {
  const level = taken(l)
  return efforts.value[level] ?? level
}

const had: Efforts = {} // what a press took off, for the next one to put back

function toggle(l: string) {
  const e = efforts.value

  if (l in e) {
    had[l] = e[l]!
    delete e[l]
    if (e.default !== l) return

    had.default = l
    delete e.default
    return
  }

  e[l] = had[l] || l
  if (had.default !== l) return

  e.default ??= l
  delete had.default
}

function setDefault(l: string) {
  if (l) efforts.value.default = l
  else delete efforts.value.default
}
</script>

<style lang="sass" scoped>
.effort
  display: grid
  grid-template-columns: repeat(8, minmax(min-content, 1fr))
  gap: 8px

  > div
    display: grid
    gap: 6px

  .chip
    justify-content: center

  .label
    font: 500 12px/24px var(--sans)
    color: var(--ink-2)

  // as wide as its column, which only the level's name can widen
  .q-field
    width: 0
    min-width: 100%

  :deep(.q-field__control)
    padding: 0 4px 0 8px

@media (max-width: 760px)
  .effort
    grid-template-columns: repeat(2, minmax(0, 1fr))
    gap: 8px 16px

    > div
      grid-template-columns: 68px minmax(0, 1fr)
      align-items: center

  .bare
    display: flex
    flex-wrap: wrap

    > div
      display: block
</style>
