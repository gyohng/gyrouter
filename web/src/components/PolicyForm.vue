<template lang="pug">
q-form(:inert="isHeld" @submit="keep")
  header.head
    h3 {{ item.id ? item.name : 'New policy' }}
    template(v-if="isDefault")
      span.chip default
      span.hint Used when a model names no policy. It can be edited, not deleted.

    .lane.push(v-if="item.id")
      q-btn.icon(
        flat
        :icon="symOutlinedFileCopy"
        aria-label="Duplicate"
        @click="emit('copy', { ...clone(form), id: '', name: unused(form.name, config.policies) })"
      )
      q-btn.icon(
        v-if="!isDefault"
        flat
        text-color="negative"
        :icon="symOutlinedDelete"
        aria-label="Delete"
        @click="drop"
      )

  section.sec
    label.field.name
      span.label Name
      q-input(
        v-model="form.name"
        :autofocus="!item.id"
        outlined
        dense
        @focus="!item.id && form.name === item.name && typeOver($event)"
      )
    header
      h2 Strategy
      span.hint Which target a request tries first. If it fails, or the request is too long for it, the next ones follow, skipping any that cool down.
    .cols.c3
      label.box.tile.pick(
        v-for="s in strategies"
        :key="s.id"
        :class="{ on: form.strategy === s.id }"
      )
        q-radio(v-model="form.strategy" :val="s.id" dense)
          b {{ s.name }}
        StrategyPicture(:of="s")
        span.hint {{ s.says }}
    label.aside(v-if="form.strategy !== 'sticky'")
      q-toggle(v-model="isKept" aria-label="Keep a conversation on one account" dense)
      span
        b Keep a conversation on one account
        span.hint Its next requests go where the last was answered, so its prompt cache stays warm. It moves only if that account fails or is busy, or after an hour's silence.
    span.hint In the pictures, each line is a target and each dot a request, left to right. Letters are conversations; a long dot is a slow request.

  section.sec
    header
      h2 When a target fails
      span.hint Durations are written like 250ms, 30s, 5m or 24h.
    .cols.c4.timing
      label.field
        span.label Retries
        NumberInput.short(v-model="form.retries")
        span.hint How often the same target is tried again after a server or network error, before it cools down.
      label.field
        span.label Targets at most
        NumberInput.short(v-model="form.attempts" placeholder="all")
        span.hint How many one request tries before it gives up. In a combo, the accounts of all its members count.
      label.field(v-for="t in COOLING" :key="t.field")
        span.label {{ t.label }}
        q-input.num.short(
          v-model="form[t.field]"
          :rules="[v => checked(t.field, v)]"
          hide-bottom-space
          outlined
          dense
        )
        span.hint {{ t.hint }}
    CooldownLine(:policy="form")
    label.aside
      q-toggle(v-model="form.probeAside" aria-label="Probe aside" dense)
      span
        b Probe aside
        span.hint On, a tiny request checks a cooled target while the real one goes on to the next. Off, the real one tries it, and waits.

  section#wait.sec
    header
      h2 How long to wait
    .cols.c3.timing
      label.field(v-for="t in PATIENCE" :key="t.field")
        span.label {{ t.label }}
        q-input.num.short(
          v-model="form[t.field]"
          :rules="[v => checked(t.field, v)]"
          hide-bottom-space
          outlined
          dense
        )
        span.hint {{ t.hint }}

  section.sec(v-if="item.id || config.models.length")
    header
      h2 Used by
      span.hint {{ count(users.length, 'model') }}
      q-btn.small.push(v-if="!item.id || config.policies.length > 1" label="Choose models")
        q-menu(anchor="bottom right" self="top right" @hide="find = ''")
          q-input.find(
            v-if="choices.length > 12"
            v-model="find"
            placeholder="Find a model"
            autofocus
            outlined
            dense
            @keydown.enter.prevent="turnFirst"
          )
          q-list(dense)
            q-item(
              v-for="m in found"
              :key="m.id"
              clickable
              role="menuitemcheckbox"
              :aria-checked="isUser(m)"
              :disable="isDefault && isUser(m) && !had[m.id]"
              @click="turn(m)"
            )
              q-item-section(side)
                q-icon(:name="isUser(m) ? symOutlinedCheck : undefined" size="16px")
              q-item-section {{ m.id }}
              q-item-section.dim(v-if="!isUser(m) && m.policy" side) {{ policyOf(m).name }}
          .empty(v-if="!found.length") Nothing by that name.
    ModelChips(:models="users")

  SaveBar(:is-new="!item.id")
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  symOutlinedCheck,
  symOutlinedDelete,
  symOutlinedFileCopy,
} from '@quasar/extras/material-symbols-outlined'
import CooldownLine from '@/components/CooldownLine.vue'
import ModelChips from '@/components/ModelChips.vue'
import NumberInput from '@/components/NumberInput.vue'
import SaveBar from '@/components/SaveBar.vue'
import StrategyPicture from '@/components/StrategyPicture.vue'
import { attempt } from '@/attempt'
import { lasting, millis } from '@/cooldown'
import { erase } from '@/erase'
import { exactFirst } from '@/find'
import { count } from '@/format'
import { leave, returning, typeOver } from '@/selection'
import { strategies } from '@/strategies'
import {
  assign,
  clone,
  config,
  finals,
  isNamed,
  modelsByName,
  DEFAULT_POLICY,
  policyOf,
  remove,
  save,
  unused,
  type Model,
  type Policy,
} from '@/stores/config'
import { edit, isHeld, store } from '@/unsaved'

const COOLING = [
  {
    field: 'backoff',
    label: 'Backoff',
    hint: 'The first cooldown after a transient error. It doubles with every failure in a row.',
  },
  {
    field: 'probe',
    label: 'Probe',
    hint: 'The longest a cooled target goes untried, whatever the upstream said about its reset.',
  },
] as const

const PATIENCE = [
  {
    field: 'wait',
    label: 'For a free target',
    hint: 'Holds a request up to this long while a target is busy or due back within it. Otherwise, and at zero, it is refused at once and told when to try again.',
  },
  {
    field: 'firstByte',
    label: 'For the first byte',
    hint: 'Moves on from a target whose stream has not even opened. Thinking in silence after that falls under the next field.',
  },
  {
    field: 'idle',
    label: 'For the next',
    hint: 'Aborts a stream that has gone silent, or a plain answer that takes this long.',
  },
] as const

// The policy to edit; one without an id is made. The form is its own copy from then on.
const props = defineProps<{ item: Policy }>()
const emit = defineEmits<{ saved: [id: string]; copy: [Policy] }>()
const router = useRouter()

// A new one's models are put on it once it is saved.
const form = edit<Policy & { models?: string[] }>(() => {
  return props.item.id ? props.item : { ...props.item, models: [] }
})

// No backoff and no wait are choices; the rest cannot be nothing.
function checked(field: string, text: string) {
  const ms = millis(text)
  if (Number.isNaN(ms)) return 'Like 30s or 5m'

  return ms > 0 || field === 'backoff' || field === 'wait' || 'Above zero'
}

// Failover keeps a conversation only when told to, the others unless told not to.
const isKept = computed({
  get: () => (form.strategy === 'failover' ? !!form.stay : !form.roam),
  set: on => {
    if (form.strategy === 'failover') form.stay = on
    else form.roam = !on
  },
})

const isDefault = computed(() => props.item.id === DEFAULT_POLICY)

const users = computed(() => modelsByName.value.filter(isUser))

// A policy tells most where there are several targets to choose among.
const choices = computed(() => {
  const isWide = (m: Model) => m.targets.length > 1
  const all = modelsByName.value
  return [...all.filter(isWide), ...all.filter(m => !isWide(m))]
})

const find = ref(''),
  found = computed(() => choices.value.filter(m => isNamed(m, find.value)))

function isUser(m: Model) {
  if (form.models) return form.models.includes(m.id)
  return (m.policy || DEFAULT_POLICY) === props.item.id
}

// Enter takes the first found and makes way for the next search.
function turnFirst() {
  const [first] = exactFirst(found.value, m => m.id, find.value)
  if (!find.value || !first) return

  if (!isUser(first)) turn(first)
  find.value = ''
}

// turn puts a model on this policy, or back on the one it was taken from: the default, if from none.
const had: Record<string, string> = {}

function turn(m: Model) {
  if (form.models) {
    const others = form.models.filter(id => id !== m.id)
    form.models = isUser(m) ? others : [...others, m.id]
    return
  }

  let policy = isDefault.value ? '' : props.item.id
  if (isUser(m)) policy = had[m.id] ?? ''
  else had[m.id] = m.policy

  void attempt(async () => {
    await assign([m.id], { policy })
    finals.value++
  })
}

// A policy goes by its strategy until it is given a name of its own.
watch(
  () => form.strategy,
  (strategy, was) => {
    if (form.name === nameFor(was)) form.name = nameFor(strategy)
  }
)

function nameFor(strategy: string) {
  const others = config.policies.filter(p => p.id !== props.item.id)
  return unused(strategies.find(s => s.id === strategy)!.name, others)
}

async function keep() {
  let id = '',
    chosen: string[] = []
  form.name = form.name.trim() || nameFor(form.strategy)
  for (const { field } of [...COOLING, ...PATIENCE]) form[field] = lasting(form[field])

  const send = async ({ models = [], ...sent }: typeof form) => {
    id = await save('policies', sent)
    chosen = models
  }

  if (!(await store(form, props.item.id, send, `${form.name} saved`))) return

  if (chosen.length) {
    isHeld.value = true // or it could be saved a second time
    await attempt(() => assign(chosen, { policy: id }))
    isHeld.value = false
  }

  emit('saved', id)
}

async function drop() {
  const { id, name } = props.item,
    n = config.models.filter(m => m.policy === id).length,
    toll = n ? ` ${count(n, 'model')} on it will go back to the default policy.` : ''

  const gone = returning(router, { id }, () => remove('policies', id))
  if (await erase(name, gone, toll)) await leave(router, {})
}
</script>

<style lang="sass" scoped>
.name
  max-width: 280px

.pick
  gap: 10px
  cursor: pointer

  &.on
    border-color: var(--accent)
    box-shadow: inset 0 0 0 1px var(--accent)

.timing
  gap: 20px 24px

.aside
  display: flex
  gap: 10px
  align-items: start
  cursor: pointer

  > .q-toggle
    margin-top: 2px // level with the first line

  > span
    display: grid
    gap: 2px

// two icons fit beside the name, so it is the hint that goes beneath
@media (max-width: 760px)
  .cols.timing
    grid-template-columns: minmax(0, 1fr)

  // so few actions leave the name room beside the way back
  .back + .q-form > .head:has(> .lane) > h3
    margin-left: 32px

  .head
    > .hint
      order: 1
      flex-basis: 100%

    > .lane
      order: 0
      flex-basis: auto

  // what is said of a number has the width beside it
  .timing > .field
    grid-template-columns: minmax(0, 1fr) auto
    column-gap: 16px

    > :nth-child(2)
      grid-area: 1 / 2 / span 2

@media (max-width: 599px)
  .pick
    grid-template-columns: minmax(0, 1fr) auto

    > .hint
      grid-column: 1 / -1

@media (min-width: 600px) and (max-width: 760px)
  .cols.c3:not(.timing)
    grid-template-columns: repeat(3, minmax(0, 1fr))
</style>
