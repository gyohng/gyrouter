<template lang="pug">
q-form(
  ref="editor"
  :inert="isHeld"
  @submit="keep()"
  @keydown.meta.enter="test"
  @keydown.ctrl.enter="test"
)
  header.head
    button.id(v-if="!isNew" type="button" title="Copy the id" @click="copy(item.id, 'Model id')")
      ModelName(:id="item.id")
    h3(v-else) New model
    span.chip(v-if="isCombo") combo
    span.chip(v-else-if="!isChat") {{ kind }}
    //- a lone target tells its own
    span.dim(v-if="saved && saved.targets.length !== 1") {{ modelHealth(saved).text }}

    .lane.push(v-if="saved")
      q-btn(
        v-if="canTest"
        :icon="symOutlinedPlayArrow"
        label="Test"
        :title="chord('↩')"
        :loading="isAsking || isStoring"
        @click="test"
      )
      q-btn.icon(
        flat
        :icon="symOutlinedReceiptLong"
        :to="{ path: '/log', query: { model: item.id } }"
        aria-label="Its requests in the log"
      )
      q-btn.icon(flat :icon="symOutlinedFileCopy" aria-label="Duplicate" @click="duplicate")
      q-btn.icon(
        flat
        text-color="negative"
        :icon="symOutlinedDelete"
        aria-label="Delete"
        @click="drop"
      )

  section.sec
    .cols.c4
      label.field.span2
        span.label Id
        q-input(v-model="form.id" placeholder="folder/name" :autofocus="isCopy" outlined dense)
        span.hint(v-if="form.id || isCopy") The name clients ask for. A path files it in a folder.
        span.hint(v-else) Pick a target below and the rest fills itself in.
      label.field
        span.label Display name
        q-input(v-model="form.meta.name" outlined dense)
      label.field
        span.label Kind
        q-select(v-model="kind" :options="KINDS" options-dense outlined dense)

  section.sec
    header
      h2 Targets
      span.hint An account that has this model, or another model here. Drag to reorder.
      q-btn.small.push(ref="adder" :icon="symOutlinedAdd" label="Add target")
        //- What is picked may go on to a field of its own; add says where the focus goes.
        TargetMenu(:self="item.id" :targets="form.targets" no-refocus @pick="add")
    TargetList(
      ref="rows"
      @mending="mending = $event"
      v-model="form.targets"
      :self="item.id"
      :is-weighted="strategy?.id === 'weighted'"
      @named="begin"
    )

  section.sec(v-if="isDeep")
    header
      h2 Resolves to
      span.hint The accounts a request for #[b {{ form.id }}] can go to.
    table.grid.dense.flush.legs
      thead
        tr
          th(scope="col" style="width: 32px") #
          th(scope="col" style="width: 60%") Credential → upstream
          th(scope="col") Through
      tbody
        tr(v-for="(l, i) in legs" :key="i")
          td.dim {{ i + 1 }}
          td
            i.st(
              :class="targetHealth(l.target).state"
              :title="targetHealth(l.target).text"
              :aria-label="targetHealth(l.target).text"
              role="img"
            )
            router-link.to(:to="{ path: '/credentials', query: { id: l.target.credential } }")
              | {{ credentialOf(l.target.credential)?.name }}
            |
            |
            span.dim → {{ l.target.model }}
            .hint(v-if="!isReady(targetHealth(l.target))") {{ targetHealth(l.target).text }}
          td
            ModelName(v-if="l.through" :id="l.through")

  section.sec(v-if="hasPolicy")
    header
      h2 Policy
    .lane.wrap
      q-select.policy(
        :model-value="form.policy || DEFAULT_POLICY"
        :options="policies"
        option-value="id"
        option-label="name"
        aria-label="Policy"
        emit-value
        map-options
        options-dense
        outlined
        dense
        @update:model-value="form.policy = $event === DEFAULT_POLICY ? '' : $event"
      )
        template(#option="{ itemProps, opt }")
          q-item(v-bind="itemProps")
            q-item-section {{ opt.name }}
            q-item-section.hint(v-if="strategies.includes(opt)" side) new
      q-btn.icon.small(
        v-if="!unmade"
        flat
        :icon="symOutlinedArrowForward"
        :to="{ path: '/policies', query: { id: form.policy || DEFAULT_POLICY } }"
        aria-label="Open the policy"
      )
      span.hint.grow {{ strategy?.says }}{{ unmade ? ' Saving makes a policy of it.' : '' }}
        template(v-if="isCombo && form.policy")
          |
          | Its member models keep their own retries, cooldowns and timeouts.
        template(v-if="isMixed")
          |
          | To keep one for last, put the others in a model of their own and use it here first, on Failover.

  section.sec(v-if="isChat")
    header
      h2 Effort
      span.hint {{ leveling }}
      q-btn.small.push(
        :icon="symOutlinedTravelExplore"
        label="Discover"
        title="Replace effort and metadata with what the upstream's own list and models.dev say"
        :disable="!canAsk"
        :loading="isAsking"
        @click="discover"
      )
    EffortMap(v-model="form.efforts" :none="unleveled" :is-told="isAllCombo")

  FoldSection(
    :key="`${isLookedUp || isPriced || isTaking}`"
    title="Metadata and price"
    :hint="reports"
    :open="isLookedUp || isPriced || isTaking"
  )
    .cols.c4
      label.field
        span.label Context, tokens
        NumberInput(v-model="form.meta.context" placeholder="not set")
      label.field
        span.label Output cap
        NumberInput(v-model="form.meta.maxOutput" placeholder="not set")
      q-toggle(v-model="form.meta.reasoning" label="Reasoning" dense)
      q-toggle(v-model="form.meta.tools" label="Tools" dense)

      .field.span2(v-for="m in MEDIA" ref="media" :key="m.field")
        span.label {{ m.label }}
        .chips
          button.chip.big(
            v-for="kind in m.kinds"
            :key="kind"
            type="button"
            :class="form.meta[m.field].includes(kind) ? 'on' : 'off'"
            :aria-pressed="form.meta[m.field].includes(kind)"
            @click="flip(form.meta[m.field], kind)"
          ) {{ kind }}
        span.hint(v-if="m.field === 'input' && !isLent") What is not ticked is refused. With none ticked, all is let through.

      label.field
        span.label Input, $ per 1M
        NumberInput(
          v-model="form.meta.price.input"
          fraction
          :autofocus="isPriced"
          placeholder="not set"
        )
      label.field
        span.label Output
        NumberInput(v-model="form.meta.price.output" fraction placeholder="not set")
      label.field
        span.label Cache read
        NumberInput(v-model="form.meta.price.cacheRead" fraction placeholder="as input")
      label.field
        span.label Cache write
        NumberInput(v-model="form.meta.price.cacheWrite" fraction placeholder="as input")

    q-checkbox(v-model="form.hidden" label="Hidden: routable, but absent from /v1/models" dense)
    template(#said)
      span.chip(v-for="s in said" :key="s") {{ s }}
    template(v-if="!isChat" #tool)
      q-btn.small(
        :icon="symOutlinedTravelExplore"
        label="Discover"
        title="Replace these with what the upstream's own list and models.dev say"
        :disable="!canAsk"
        :loading="isAsking"
        @click.stop="discover"
      )

  FoldSection(
    title="Extra fields"
    hint="Merged into this model's entry in /v1/models."
    :open="!!form.meta.extra"
  )
    JsonField(v-model="form.meta.extra")
    template(#said)
      span.chip(v-for="(_, k) in form.meta.extra" :key="k") {{ k }}

  section.sec(v-if="users.length")
    header
      h2 Used by
      span.hint {{ count(users.length, 'model') }}
    ModelChips(:models="users")

  ModelKeys(v-if="saved" :id="item.id")

  ModelSpeed(v-if="saved && isChat" :id="item.id")

  SaveBar(:is-new="isNew" :is-busy="isDue")

  TrialDialog(v-if="isTesting" :what="{ model: item.id }" @done="isTesting = false")
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Notify, type QBtn, type QForm } from 'quasar'
import {
  symOutlinedAdd,
  symOutlinedArrowForward,
  symOutlinedDelete,
  symOutlinedFileCopy,
  symOutlinedPlayArrow,
  symOutlinedReceiptLong,
  symOutlinedTravelExplore,
} from '@quasar/extras/material-symbols-outlined'
import EffortMap from '@/components/EffortMap.vue'
import FoldSection from '@/components/FoldSection.vue'
import JsonField from '@/components/JsonField.vue'
import ModelChips from '@/components/ModelChips.vue'
import ModelSpeed from '@/components/ModelSpeed.vue'
import ModelKeys from '@/components/ModelKeys.vue'
import ModelName from '@/components/ModelName.vue'
import NumberInput from '@/components/NumberInput.vue'
import SaveBar from '@/components/SaveBar.vue'
import TargetList from '@/components/TargetList.vue'
import TargetMenu from '@/components/TargetMenu.vue'
import TrialDialog from '@/components/TrialDialog.vue'
import { attempt, copy } from '@/attempt'
import { chord } from '@/chord'
import { erase } from '@/erase'
import { count, price, short } from '@/format'
import { leave, returning } from '@/selection'
import { strategies, type Strategy } from '@/strategies'
import { lastAsked } from '@/stores/analytics'
import {
  clone,
  config,
  credentialOf,
  DEFAULT_POLICY,
  filed,
  folderOf,
  folderFor,
  isPeer,
  modelOf,
  modelsByName,
  newModel,
  newTarget,
  policyOf,
  removeModels,
  save,
  tollOf,
  unused,
  type Model,
  type Target,
} from '@/stores/config'
import { describe, isReady, modelHealth, targetHealth, upstreamModel } from '@/stores/state'
import { useAsked } from '@/selection'
import { changes, edit, isHeld, isStoring } from '@/unsaved'

type Leg = { target: Target; through: string }

const KINDS = [
  'chat',
  'embedding',
  'image',
  'speech',
  'transcription',
  'realtime',
  'moderation',
  'rerank',
  'video',
]

const MEDIA = [
  { field: 'input', label: 'Takes', kinds: ['text', 'image', 'file', 'audio', 'video'] },
  { field: 'output', label: 'Gives', kinds: ['text', 'image', 'audio'] },
] as const

// The model to edit; one that is not there yet is made, and may come with a name. The form is its own copy from then on, and
// leaves the saving to the page: a renamed model is another thing in the list, and its form
// is gone before it could say what it became.
// folder: the one on show, where a new model is filed to begin with
const props = defineProps<{ item: Model; folder?: string; credential?: string }>()
const emit = defineEmits<{ save: [form: Model, isTried: boolean]; copy: [Model] }>()
const router = useRouter()

// ?fallback in the address, as a request that failed has it, starts with another target.
const adder = useTemplateRef<QBtn>('adder'),
  rows = useTemplateRef<InstanceType<typeof TargetList>>('rows')
useAsked(() => adder.value?.$el.click(), 'fallback')

const isNew = !modelOf(props.item.id)

const form = edit(() => begun(clone(props.item)))

const isTesting = ref(false),
  isAsking = ref(false)

// ?window in the address, where a client is not told the context window, looks it up.
const isLookedUp = ref(false)
useAsked(() => {
  isLookedUp.value = true
  if (canAsk.value) void discover()
}, 'window')

// ?price in the address, where a cost is not known, begins with it.
const isPriced = ref(false)
useAsked(() => (isPriced.value = true), 'price')

// ?takes in the address, as a picture turned away has it, begins with what the model takes.
const media = useTemplateRef<HTMLElement[]>('media'),
  isTaking = ref(false)

useAsked(() => {
  isTaking.value = true
  void nextTick(() => media.value?.[0]?.querySelector('button')?.focus())
}, 'takes')

// The target that is to ask for another model. Once saved so, it is tried.
let mending = ''
watch(
  () => props.item,
  ({ targets }) => {
    if (!mending || targets.some(t => `${t.credential}/${t.model}` === mending)) return

    mending = ''
    isTesting.value = canTest.value
  }
)

// A new model begins with the one target it cannot answer without.
function begun(m: Model) {
  if (!isNew) return m

  if (!m.id && props.folder) m.id = `${props.folder}/`
  if (!m.targets.length) m.targets.push(newTarget())

  const [one, another] = config.credentials,
    likely = another ? props.credential : one?.id
  if (m.targets[0]!.use === undefined) m.targets[0]!.credential ||= likely ?? ''
  return m
}

// What is found is laid over the form, there to be saved or discarded.
async function learn() {
  const first = () => legs.value[0]?.target,
    { credential, model } = first()!

  isAsking.value = true
  try {
    const found = await upstreamModel(credential!, model!)

    // The target was changed meanwhile: this is about another model.
    if (first()?.credential === credential && first()?.model === model) describe(form, found)
  } finally {
    isAsking.value = false
  }
}

// Where it is not set, the router goes by the name. That it is for chat needs saying only where
// it was taken for something else, or may yet be: a new one has no name to go by.
const kind = computed({
  get: () => form.meta.kind || config.kinds[props.item.id] || 'chat',
  set: k => {
    const { id } = props.item
    form.meta.kind = k === 'chat' && id && !config.kinds[id] ? '' : k
  },
})

// The copy has another name to go by, or none yet, and is for the same, in the same folder.
function duplicate() {
  const copy = clone(form),
    folder = folderOf(props.item.id)

  if (!isChat.value) copy.meta.kind = kind.value
  emit('copy', { ...copy, id: folder && `${folder}/` })
}

// Only what writes an answer thinks about it, and does so at a speed.
const isChat = computed(() => kind.value === 'chat')
const canTest = computed(() => ['chat', 'embedding'].includes(kind.value)) // with a hello

const canAsk = computed(() => {
  const target = legs.value[0]?.target
  return !!target?.credential && !!target.model
})

async function discover() {
  const was = JSON.stringify(form)
  const isChanged = () => JSON.stringify(form) !== was

  if ((await attempt(learn)) && !isChanged()) {
    Notify.create({ message: 'Nothing new is known of it' })
  }
}

// A model is filled in from the target it begins with, and again from another picked in its
// place. What the operator wrote meanwhile stays, and so does a name once it is saved.
const { id, meta, efforts } = clone(form)
let given = { id: id.endsWith('/') ? id : '', meta, efforts },
  turn = 0

watch(
  () => JSON.stringify([props.item.meta, props.item.efforts]),
  () => (given = clone(props.item))
)

async function begin(t: Target) {
  if (form.targets[0] !== t) return

  const { credential, model } = t
  const fresh = clone(props.item)

  if (isNew) {
    const folder = folderOf(props.item.id) || props.folder
    fresh.id = filed(folder || folderFor(credential!), model!)
    if (form.id === given.id) form.id = fresh.id
    given.id = fresh.id
  }

  const [first] = props.item.targets,
    isSame = first?.credential === credential && first?.model === model,
    isBack = !isNew && isSame

  const mine = ++turn
  isAsking.value = true
  // One its upstream does not list is described by hand.
  const ask = () => upstreamModel(credential!, model!).catch(() => undefined),
    named = () => upstreamModel(first!.credential!, first!.model!).catch(() => undefined),
    // an old account that does not answer would only keep the new one waiting
    isThere = !!first?.credential && targetHealth(first).cooling?.class !== 'network',
    hadName = !isNew && !isSame && isThere && !!first.model && !!fresh.meta.name

  const [found, was] = await Promise.all([
    isBack ? undefined : ask(),
    hadName ? named() : undefined,
  ])

  if (mine !== turn) return // another was picked meanwhile, and is asked about by itself
  isAsking.value = false
  if (t.credential !== credential || t.model !== model) return

  // Another model's price is not this one's, known or not.
  if (!isSame) fresh.meta.price = newModel().meta.price
  if (was?.name === fresh.meta.name) fresh.meta.name = ''

  if (found) {
    if (found.input && !found.efforts) fresh.efforts = {}
    describe(fresh, found)
  }

  lay(form.meta, given.meta, fresh.meta)
  lay(form, { efforts: given.efforts }, { efforts: fresh.efforts })

  // Levels of its own would stand in the way of the model's, where they are the same.
  if (JSON.stringify(t.efforts) === JSON.stringify(form.efforts)) t.efforts = {}
  given = clone(fresh)
}

// Whatever comes first is begun with, wherever it stood before.
watch(
  () => form.targets[0],
  (now, was) => {
    if (!was || !now?.credential || !now.model || now.model === was.model) return
    void begin(now)
  }
)

// lay replaces what is still as it was given.
function lay<T extends object>(over: T, was: Partial<T>, now: Partial<T>) {
  for (const k of Object.keys(now) as (keyof T)[]) {
    if (JSON.stringify(over[k]) === JSON.stringify(was[k])) Object.assign(over, { [k]: now[k] })
  }
}

// Save was pressed while the first target is still being looked up.
const isDue = ref(false)

async function keep(isTried = false) {
  if (isHeld.value || isDue.value) return

  // What is being looked up is saved too, unless the form is gone by then.
  if (isAsking.value) {
    isDue.value = true
    await new Promise<void>(done => watch(isAsking, () => done(), { once: true }))
    isDue.value = false
    if (!editor.value) return
  }

  form.id = form.id.trim()
  for (const t of form.targets) if (t.model) t.model = t.model.trim()

  if (unmade.value) {
    isHeld.value = true
    const isMade = await attempt(makePolicy)
    isHeld.value = false
    if (!isMade) return
  }

  emit('save', form, isTried)
}

// The new policy differs from the one the model was on by its strategy alone. A copy may have
// been on one that was never made.
async function makePolicy() {
  const { id: strategy, name } = unmade.value!
  const was = config.policies.find(p => p.id === props.item.policy) ?? policyOf(newModel())
  const like = { ...was, id: '', name: unused(name, config.policies), strategy }
  form.policy = await save('policies', like)
}

// What is in the form is what is to be tried, so it is saved first. The page does the saving, and
// asks for the test by ?test: a renamed model has another form by then.
const editor = useTemplateRef<QForm>('editor')
useAsked(() => (isTesting.value = true), 'test')

async function test() {
  if (!canTest.value || isStoring.value || !(await editor.value!.validate())) return

  if (saved.value && !changes.value.length) {
    isTesting.value = true
    return
  }

  mending = ''
  await keep(true)
}

const saved = computed(() => modelOf(props.item.id))
const users = computed(() => {
  const isUser = (m: Model) => saved.value && m.targets.some(t => t.use === props.item.id)
  return modelsByName.value.filter(isUser)
})
// A copy has it all but a name.
const isCopy = isNew && props.item.targets.some(t => t.model || t.use)

const isCombo = computed(() => form.targets.some(t => t.use !== undefined))

const isAllCombo = computed(() => isCombo.value && form.targets.every(t => t.use !== undefined))

// A CLI takes only the levels it has.
const unleveled = computed(() => {
  const isCLI = form.targets.some(t => credentialOf(t.credential)?.method === 'cli')
  return isCLI ? 'a CLI gets the nearest it has to what a client asks for' : undefined
})

const leveling = computed(() => {
  if (isAllCombo.value)
    return 'What clients are told it accepts. Each member sends by its own levels and default.'

  const said = 'The levels this model accepts, and what is sent upstream for each.'
  return isCombo.value ? `${said} Its member models keep their own.` : said
})

const legs = computed(() => reached(form.targets, ''))

// Where each target comes down to one account, the list of targets says which.
const isDeep = computed(() => form.targets.some(t => reached([t], '').length > 1))

// A strategy no policy has yet can be picked as well, and gets its policy when the model is saved.
const policies = computed(() => {
  const isFree = (s: Strategy) => !config.policies.some(p => p.strategy === s.id)
  return [...config.policies, ...strategies.filter(isFree)]
})

const unmade = computed(() => strategies.find(s => s.id === form.policy))

const strategy = computed(() => {
  if (unmade.value) return unmade.value

  const policy = config.policies.find(p => p.id === (form.policy || DEFAULT_POLICY))
  return strategies.find(s => s.id === policy?.strategy)
})

// With one target and one policy there is nothing to choose.
const hasPolicy = computed(
  () => !!form.policy || form.targets.length > 1 || config.policies.length > 1
)

// Some give the same model a maker's name in front.
const isUnlike = computed(() => {
  const named = form.targets.filter(t => t.model).map(t => t.model!.split('/').pop())
  return new Set(named).size > 1
})

const isLent = computed(() => form.targets[0]?.use !== undefined)

const reports = computed(() => {
  if (!isLent.value && isUnlike.value)
    return 'What /v1/models reports. All targets are counted at this one price: add them as models to have each at its own.'
  if (!isLent.value) return 'What /v1/models reports, and costs are counted by.'

  return "What /v1/models reports: its first member's, while there is no more here than a context or an output limit. Costs go by the member that answers."
})

// What the closed metadata says.
const said = computed(() => {
  const { context, reasoning, tools } = form.meta
  const { input, output } = form.meta.price
  const list: string[] = []

  if (context) list.push(`${short(context)} context`)
  const whose = !isCombo.value && isUnlike.value ? ' for every target' : ''
  if (input || output) list.push(`$${price(input)} / $${price(output)}${whose}`)
  if (reasoning) list.push('reasoning')
  if (tools) list.push('tools')
  if (form.hidden) list.push('hidden')

  return list
})

// The credentials a list of targets comes down to, and the model each was reached through.
function reached(targets: Target[], through: string, seen = new Set<string>()): Leg[] {
  return targets.flatMap(t => {
    if (t.use === undefined) return [{ target: t, through }]

    const used = modelOf(t.use)
    if (!used || t.parked || seen.has(used.id)) return []

    return reached(used.targets, used.id, new Set(seen).add(used.id))
  })
}

// A policy other than failover that has unlike accounts to go round.
const isMixed = computed(() => {
  if (strategy.value?.id === 'failover' || form.targets.length < 3) return false

  const [first, ...rest] = form.targets.map(t => credentialOf(t.credential))
  return rest.some(c => !c || (c !== first && !isPeer(c, first)))
})

// A target goes after those of its own provider: a second subscription before the paid key.
function add(target: Partial<Target>) {
  // The row a new model starts with is not wanted where it stands on other models.
  if (target.use) form.targets = form.targets.filter(t => t.use || t.model)

  const own = credentialOf(target.credential),
    isNear = (t: Target) => !!own && isPeer(own, credentialOf(t.credential))

  const at = form.targets.findLastIndex(isNear) + 1 || form.targets.length
  form.targets.splice(at, 0, { ...newTarget(), ...target })
  if (target.use) setTimeout(toLast) // once the menu lets go of the focus
}

// The last target's handle, where the arrows put it in its place.
function toLast() {
  rows.value?.$el.lastElementChild.querySelector('.grip').focus()
}

function flip(list: string[], value: string) {
  const at = list.indexOf(value)

  if (at < 0) list.push(value)
  else list.splice(at, 1)
}

async function drop() {
  const { id } = props.item
  const toll = async () => (await lastAsked('models', [id])) + tollOf('', [id])

  const gone = returning(router, { model: id }, () => removeModels([id]))
  if (await erase(id, gone, toll)) await leave(router, {})
}
</script>

<style lang="sass" scoped>
.policy
  width: 200px

// the id is a button that copies it, and looks like the title it is
button.id
  min-width: 0
  text-align: left
  margin-block: -6px // room for a finger, at no cost to the line
  padding: 6px 0
  border: 0
  background: none
  font: inherit
  cursor: copy

// names are read whole here, over two lines if need be
.legs td
  padding-block: 6px
  white-space: normal
  overflow-wrap: anywhere

  .st
    margin-right: 8px

  .hint
    margin-left: 18px

  .model
    display: inline

@media (max-width: 760px)
  .policy
    flex: 1

    ~ .hint
      flex-basis: 100%
</style>
