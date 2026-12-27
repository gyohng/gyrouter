<template lang="pug">
.box.list(v-drag="move")
  .target(
    v-for="(t, i) in targets"
    :key="idOf(t)"
    :class="{ parked: isParked(t) }"
    :style="{ '--at': i }"
  )
    .lane
      q-icon.grip(
        :name="symOutlinedDragIndicator"
        tabindex="0"
        role="button"
        aria-hidden="false"
        :aria-label="`Move ${t.use ?? credentialName(t.credential ?? '')}, ${i + 1} of ${targets.length}: drag it, or use the arrow keys`"
      )
      span.ord

      template(v-if="t.use !== undefined")
        q-select.grow(
          :ref="el => sources.set(t, el as QSelect)"
          v-model="t.use"
          :options="members"
          aria-label="Model"
          input-debounce="0"
          use-input
          fill-input
          hide-selected
          options-dense
          outlined
          dense
          @filter="(typed, done) => seek(typed === t.use ? '' : typed, done)"
        )
        q-btn.icon.small(
          flat
          :icon="symOutlinedArrowForward"
          :to="{ query: { model: t.use } }"
          :aria-label="`Open ${t.use}`"
        )

      template(v-else)
        q-select.grow(
          :ref="el => sources.set(t, el as QSelect)"
          v-model="t.credential"
          :options="credentialsByName"
          option-value="id"
          option-label="name"
          aria-label="Credential"
          emit-value
          map-options
          options-dense
          outlined
          dense
          @update:model-value="offer(t)"
        )
          template(#selected-item="{ opt }")
            span.ellipsis(:title="opt.name") {{ opt.name }}
          template(#option="{ itemProps, opt }")
            q-item(v-bind="itemProps")
              q-item-section(style="flex: 1 1 auto")
                span.state
                  i.st(:class="accountHealth(opt.id).state")
                  | {{ opt.name }}
              q-item-section(v-if="spentNote(opt.id)" side)
                span.hint {{ spentNote(opt.id) }}
        q-select.grow(
          :ref="el => fields.set(t, el as QSelect)"
          :model-value="t.model"
          :options="found"
          :title="t.model"
          aria-label="Upstream model"
          placeholder="upstream's name"
          input-debounce="0"
          use-input
          fill-input
          hide-selected
          hide-dropdown-icon
          options-dense
          outlined
          dense
          @filter="(typed, done, abort) => suggest(t, typed, done, abort)"
          @input-value="pick(t, $event)"
          @update:model-value="pick(t, $event)"
          @keydown.enter="complete(t)"
          @focus="enter(t)"
          @popup-hide="settle(t)"
        )
        q-btn.icon.small(
          flat
          :icon="open.has(t) ? symOutlinedKeyboardArrowUp : symOutlinedKeyboardArrowDown"
          :aria-label="open.has(t) ? 'Hide extras' : 'Show extras'"
          @click="toggle(t)"
        )

      template(v-if="isWeighted")
        NumberInput.weight(
          v-model="t.weight"
          :aria-label="`Weight of target ${i + 1}`"
          title="How many of the requests it gets, compared with the other targets"
          placeholder="1"
        )
        span.dim.part {{ part(t) }}

      q-btn.icon.small(
        flat
        :icon="t.parked ? symOutlinedPlayArrow : symOutlinedPause"
        :aria-label="t.parked ? 'Unpark' : 'Park: keep it, but stop using it'"
        @click="t.parked = !t.parked"
      )
      q-btn.icon.small(
        flat
        :icon="symOutlinedClose"
        aria-label="Remove target"
        @click="targets.splice(i, 1)"
      )

    .why(v-if="health[i]")
      i.st(:class="health[i].state")
      div
        | {{ health[i].text }}
        |
        span.dim(v-if="t.use && sole(t)") · {{ cooledName(sole(t)) }}
        .hint.quoted(v-if="health[i].cooling")
          SaidText(:text="health[i].cooling!.message")
        .hint(v-if="spentOf(t.credential)") {{ spentOf(t.credential) }}
      q-btn.icon.small.push(
        v-if="t.credential"
        flat
        :icon="symOutlinedArrowForward"
        :to="{ path: '/credentials', query: { id: t.credential } }"
        :aria-label="`Open ${credentialName(t.credential)}`"
        :title="`Open ${credentialName(t.credential)}`"
      )
      q-btn.small.push(v-if="isRefused(t, health[i])" v-bind="cure(t, health[i])")
      q-btn.small.push(
        v-else-if="health[i].cooling"
        :label="canAsk(health[i]!.cooling!.key) ? 'Try now' : 'Reset'"
        :loading="retrying.has(health[i]!.cooling!.key)"
        @click="tryAgain([health[i]!.cooling!.key])"
      )
      q-btn.small.push(
        v-else-if="!t.parked && credentialOf(t.credential)?.parked"
        label="Unpark"
        @click="bringBack(credentialOf(t.credential)!)"
      )
      q-btn.small.push(
        v-else-if="!t.use && health[i].state === 'untried' && canAsk(keyOf(t))"
        label="Test"
        :loading="retrying.has(keyOf(t))"
        @click="tryAgain([keyOf(t)])"
      )

    .why(v-else-if="t.credential && !t.model && refusals.has(t.credential)")
      .hint Its models could not be listed, so type the name. {{ refusals.get(t.credential) }}

    .more(v-if="open.has(t)")
      label.field
        span.label Concurrent requests
        NumberInput.short(v-model="t.limit" placeholder="no limit")
        span.hint Of this model on this account. The credential's own limit, if it has one, holds as well.

      //- What shapes an HTTP request means nothing to a process.
      template(v-if="credentialOf(t.credential)?.method === 'http'")
        .field
          span.label Extra fields
          ExtraFields(v-model="t.extra" :kinds="kindsOf(credentialOf(t.credential))")
          span.hint Merged after the credential's own. A value overrides the client's; null removes the field.

        .field
          span.label Quirk overrides
          CompatFields(
            v-if="isSet(t.compat)"
            v-model="t.compat"
            :under="credentialOf(t.credential)!.compat"
          )
          .lane(v-else)
            span.hint.grow None here: those of the credential are used.
            q-btn.small(label="Override" @click="shown.add(t.compat)")

      .field
        span.label Effort levels of its own
        EffortMap(v-if="isSet(t.efforts)" v-model="t.efforts" none="those of the model are used")
        .lane(v-else)
          span.hint.grow None here: those of the model are used.
          q-btn.small(label="Set" @click="shown.add(t.efforts)")

      .field(v-if="learnedBy(t).length")
        span.label Learned from upstream errors
        .lane(v-for="l in learnedBy(t)" :key="l.key")
          span.dim {{ l.dialect }}
          span.chip(v-for="s in l.said" :key="s") {{ s }}
          q-btn.small.push(label="Forget" @click="attempt(() => forget(l.key))")

  .empty(v-if="!targets.length") No targets yet. A model needs one to answer.
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { QSelect } from 'quasar'
import {
  symOutlinedArrowForward,
  symOutlinedClose,
  symOutlinedDragIndicator,
  symOutlinedKeyboardArrowUp,
  symOutlinedKeyboardArrowDown,
  symOutlinedPause,
  symOutlinedPlayArrow,
} from '@quasar/extras/material-symbols-outlined'
import CompatFields from '@/components/CompatFields.vue'
import EffortMap from '@/components/EffortMap.vue'
import ExtraFields from '@/components/ExtraFields.vue'
import NumberInput from '@/components/NumberInput.vue'
import SaidText from '@/components/SaidText.vue'
import { vDrag } from '@/drag'
import { attempt } from '@/attempt'
import { exactFirst, fits } from '@/find'
import { bringBack } from '@/park'
import { canAsk, retrying, tryAgain } from '@/retry'
import { useAsked } from '@/selection'
import {
  bare,
  clone,
  credentialName,
  credentialOf,
  credentialsByName,
  isParked,
  isPeer,
  kindsOf,
  modelOf,
  modelsByName,
  newTarget,
  type Efforts,
  type Target,
} from '@/stores/config'
import { accountHealth, spentNote, spentOf } from '@/stores/quota'
import {
  cooledName,
  forget,
  isOf,
  isRefused,
  state,
  targetHealth,
  cure,
  upstreamModels,
  type Learned,
  type Listed,
} from '@/stores/state'

// A model's targets, in the order they are tried. `self` is the model being edited, which
// cannot be a target of its own.
const props = defineProps<{ self: string; isWeighted: boolean }>()
const targets = defineModel<Target[]>({ required: true })
const emit = defineEmits<{
  named: [Target] // chosen from what the upstream has
  mending: [key: string] // to be asked for another model
}>()

// ?target in the address, "<credential>/<upstream model>", as a target its upstream does not
// know has it, starts with what else there is.
useAsked(key => void change(key), 'target')

async function change(key: string) {
  const t = targets.value.find(t => isOf(t, key))
  if (!t) return

  emit('mending', keyOf(t))
  await list(t)
  fields.get(t)?.$el.querySelector('input').select()
}

const open = reactive(new Set<Target>()),
  shown = reactive(new Set<object>())

const found = ref<string[]>([])

const others = computed(() => modelsByName.value.map(m => m.id).filter(id => id !== props.self))
const sought = ref(''),
  members = computed(() => {
    const some = others.value.filter(id => fits(id, sought.value))
    return exactFirst(some, id => id, sought.value)
  })

// What each credential's upstream says it has, asked once for as long as this list lives.
const lists = new Map<string, Listed[]>()
const refusals = reactive(new Map<string, string>())
const early = new Set<Target>() // named before their list came

const offered = new Set<Target>() // given a credential, and not yet asked for a model

const opened = ref('') // the name in the field when it was entered: no search, the list is whole

// Enter takes the first found.
function seek(typed: string, done: Done) {
  done(
    () => (sought.value = typed),
    field => typed && field.setOptionIndex(0)
  )
}

// A list that did not come is asked for again.
function enter(t: Target) {
  const id = t.credential ?? ''
  opened.value = t.model ?? ''
  if (refusals.delete(id)) lists.delete(id)
}

type Done = (apply: () => void, then?: (field: QSelect) => void) => void

async function known(id: string) {
  if (!lists.has(id)) {
    const none = (e: Error) => {
      refusals.set(id, e.message)
      return []
    }
    lists.set(id, await upstreamModels(id).catch(none))

    for (const e of early) {
      if (e.credential !== id) continue

      early.delete(e)
      if (!isSet(e.efforts)) e.efforts = family(e)
    }
  }

  return lists.get(id)!.map(l => l.id)
}

// follow gives a target the settings that another account at the same place has for its model.
const followed = new WeakMap<Target, string>()
const settings = ({ extra, compat, efforts }: Target) => JSON.stringify([extra, compat, efforts])

function follow(t: Target, name: string) {
  const own = credentialOf(t.credential)!
  const peer = targets.value.find(o => o.model === name && isPeer(own, credentialOf(o.credential)))
  if (!peer) return

  const { extra, compat, efforts } = clone(peer)
  Object.assign(t, { extra, compat, efforts })
  followed.set(t, settings(t))
}

async function suggest(t: Target, typed: string, done: Done, abort: () => void) {
  const id = t.credential ?? '',
    names = await known(id)

  if ((t.credential ?? '') !== id) return abort() // another was picked meanwhile

  const q = typed === opened.value ? '' : typed
  const show = () => (found.value = names.filter(m => fits(m, q)))

  // Another account is mostly there for the same model, and upstream it mostly has the name it
  // was asked for by here.
  const same =
    offered.delete(t) &&
    (names.find(n => targets.value.some(o => o.model === n)) ?? names.find(n => n === props.self))
  if (!same || t.model) return done(show)

  pick(t, same)
  follow(t, same)
  done(show, field => {
    field.updateInputValue(same, true) // which it does not do by itself while it loads
    field.hidePopup()
  })
}

// The levels a target's model was listed with, if it is a family of one model for each.
function family(t: Target): Efforts {
  const l = lists.get(t.credential ?? '')?.find(l => l.id === t.model)
  return l?.id.includes('{effort}') ? Object.fromEntries((l.efforts ?? []).map(e => [e, e])) : {}
}

// Naming a family sets its levels, in place of those of the family before it but not of the
// operator's own.
function pick(t: Target, model: string) {
  if (model === t.model) return

  // what came with another model goes with it, unless it was changed here
  if (followed.get(t) === settings(t)) Object.assign(t, newTarget())
  followed.delete(t)

  const said = (e: Efforts) => Object.entries(e).sort().join()
  const isOwn = isSet(t.efforts) && said(t.efforts) !== said(family(t))

  t.model = model
  if (!isOwn) t.efforts = family(t)
  if (!lists.has(t.credential ?? '')) early.add(t)
}

// Enter takes the one name that is left of a search. Any other way out keeps what was typed.
function complete(t: Target) {
  const typed = t.model
  if (!typed || typed === opened.value) return

  const [name, ...more] = lists.get(t.credential ?? '')?.filter(l => fits(l.id, typed)) ?? []
  if (!name || more.length) return

  pick(t, name.id)
  fields.get(t)!.updateInputValue(name.id, true)
}

// The arrow keys try one name after another on the way to a choice: it is made once the list
// closes on one the upstream has.
const settled = new WeakMap<Target, string>()

function settle(t: Target) {
  const isListed = lists.get(t.credential ?? '')?.some(l => l.id === t.model)
  const name = keyOf(t)
  if (!isListed || settled.get(t) === name) return

  settled.set(t, name)
  emit('named', t)
}

const sources = new WeakMap<Target, QSelect>(),
  fields = new WeakMap<Target, QSelect>()

// A target just added has its credential, or its model here, to be picked,
async function begin(t?: Target) {
  if (!t || (t.use ?? t.model)) return
  if (t.credential) return offer(t)

  await nextTick()
  sources.get(t)?.showPopup()
}

watch(
  () => [...targets.value],
  (now, was = []) => void begin(now.findLast(t => !was.includes(t))),
  { immediate: true }
)

// and with that picked, its models are what comes next.

async function offer(t: Target) {
  if (t.model) return recheck(t)

  offered.add(t)
  await list(t)
}

// Another account may have the model by another name. Who has gone on meanwhile is left alone.
async function recheck(t: Target) {
  const { credential, model } = t
  const names = await known(credential!)

  const isSame = t.credential === credential && t.model === model,
    isHere = sources.get(t)?.$el.contains(document.activeElement)
  if (!isSame || !isHere || !names.length || names.some(n => bare(n) === bare(model!))) return

  await list(t)
  fields.get(t)?.$el.querySelector('input').select()
}

async function list(t: Target) {
  await new Promise(done => setTimeout(done)) // the menu it came from holds the focus till then

  const field = fields.get(t)!
  field.$el.scrollIntoView({ block: 'nearest' })
  field.showPopup()
}

// A target keeps its row, and the editors in it, when the rows are reordered.
const ids = new WeakMap<Target, number>()
let next = 0

function idOf(t: Target) {
  if (!ids.has(t)) ids.set(t, next++)
  return ids.get(t)!
}

function move(from: number, to: number) {
  if (to < 0 || to >= targets.value.length) return

  const [t] = targets.value.splice(from, 1)
  targets.value.splice(to, 0, t!)
}

// 3 of 3, 1 and 1 → "60%"
function part(t: Target) {
  if (isParked(t)) return '–'

  const all = targets.value.filter(o => !isParked(o)).reduce((sum, o) => sum + (o.weight || 1), 0)
  return `${Math.round(((t.weight || 1) / all) * 100)}%`
}

// "<credential>/<upstream model>" of a model's one account, if it has no more
function sole(t: Target): string | undefined {
  if (!t.use) return keyOf(t)

  const { targets } = modelOf(t.use)!
  if (targets.length === 1) return sole(targets[0]!)
}

// as a cooldown names it
function keyOf(t: Target) {
  return `${t.credential}/${t.model}`
}

function toggle(t: Target) {
  if (!open.delete(t)) open.add(t)
}

function isSet(o: object) {
  return Object.keys(o).length > 0 || shown.has(o)
}

// Nothing is said of a target that is still being filled in.
const health = computed(() =>
  targets.value.map(t => {
    const isWhole = t.use ? modelOf(t.use) : t.credential && t.model
    return isWhole ? targetHealth(t) : undefined
  })
)

function lessons(l: Learned) {
  return [
    l.thinking && `thinking: ${l.thinking}`,
    l.maxTokens && `maxTokens: ${l.maxTokens}`,
    l.noDeveloper && 'noDeveloper',
    l.systemFirst && "later system messages as the user's",
    l.shortCalls && 'short tool call ids',
    l.thoughts && 'thinking with every reply',
    l.byResponses && 'tools over Responses',
    l.signed && 'a stand-in signature on tool calls',
    l.oneSampler && 'drops top_p beside temperature',
    l.freeTools && 'no thinking when a tool is forced',
    l.levels && `levels ${l.levels.join(' ')}`,
    l.maxOutput && `cap ${l.maxOutput}`,
    ...(l.drop ?? []).map(d => `drops ${d}`),
    ...(l.dropSaid ?? []).map(d => `drops ${d} of messages`),
  ].filter(Boolean)
}

// What the target has taught, one entry for each dialect it was spoken to in.
function learnedBy(t: Target) {
  const prefix = `${t.credential}/${t.model}/`
  const own = Object.entries(state.learned).filter(([key]) => key.startsWith(prefix))

  return own.map(([key, l]) => ({ key, dialect: key.slice(prefix.length), said: lessons(l) }))
}
</script>

<style lang="sass" scoped>
.q-select
  scroll-margin-bottom: 280px // room for its list, and for the foot with Save

.list
  display: grid
  grid-template-columns: minmax(0, 1fr)

.target
  order: var(--to, var(--at))

  // whichever comes first has it on the box's own line
  &:not(.lifted)
    box-shadow: 0 -13px 0 -12px var(--line) // short of the box's round corners

  &.parked > .lane
    opacity: 0.5

  > .lane
    padding: 8px 8px 0 4px

    &:last-child
      padding-bottom: 8px

  &:last-child .more
    border-radius: 0 0 6px 6px

.ord
  counter-reset: place calc(var(--to, var(--at)) + 1)
  width: 14px
  font: 500 11px/1 var(--sans)
  color: var(--ink-3)
  text-align: center

  &:before
    content: counter(place)

.weight
  width: 56px

.part
  width: 32px
  font-size: 12px

.why
  display: flex
  align-items: flex-start
  gap: 6px
  padding: 0 8px 4px 52px
  font-size: 12px
  line-height: 16px
  color: var(--ink-2)

  > .push ~ .push
    margin-left: 0

  // level with a button, which stands beside the first line
  > div
    padding-block: 4px

  .st
    margin-top: 7px

    &.untried
      margin-top: 9px

.more
  display: grid
  gap: 16px
  padding: 14px 16px 16px 52px
  border-top: 1px solid var(--line)
  background: var(--paper)

.empty
  padding: 24px

@media (max-width: 560px)
  .target > .lane:has(.grow + .grow, .weight)
    flex-wrap: wrap

    > .ord + .grow
      flex-basis: calc(100% - 60px)

      + .grow
        flex-basis: 90px
        margin-left: 12px // in line with what is said below it

      // a model has no such field, and what it has stays on the right
      + .q-btn
        margin-left: auto

@media (max-width: 760px)
  .why, .more
    padding-left: 16px
</style>
