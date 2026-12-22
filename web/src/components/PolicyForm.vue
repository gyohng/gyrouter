<template lang="pug">
q-form(:inert="isHeld" @submit="keep")
  header.head
    h3 {{ item.name }}
    template(v-if="isDefault")
      span.chip default
      span.hint Used when a model names no policy. It can be edited, not deleted.

    .lane.push
      q-btn.icon(
        flat
        :icon="symOutlinedFileCopy"
        aria-label="Duplicate"
        @click="emit('copy', { ...clone(form), id: '', name: `${form.name} copy` })"
      )
      q-btn.icon(
        v-if="item.id && !isDefault"
        flat
        text-color="negative"
        :icon="symOutlinedDelete"
        aria-label="Delete"
        @click="drop"
      )

  section.sec
    header
      h2 Strategy
      span.hint Where the walk starts. From there it goes on in list order, wrapping around, skipping targets that are cooling.
    label.field.name
      span.label Name
      q-input(v-model="form.name" :autofocus="!item.id" outlined dense)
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
    span.hint In the pictures each line is a target and each dot a request, left to right. A letter is a conversation, and a long dot a request that takes longer.

  section.sec
    header
      h2 Timing
      span.hint Durations as you would say them: 250ms, 2s, 5m.
    .cols.c3.timing
      label.field
        span.label Retries
        NumberInput.short(v-model="form.retries")
        span.hint Tries again on the same target after a server or network error, before cooling it.
      label.field
        span.label Targets at most
        NumberInput.short(v-model="form.attempts")
        span.hint How many targets one request tries before it gives up. Empty tries them all.
      label.field(v-for="t in TIMES" :key="t.field")
        span.label {{ t.label }}
        q-input.num.short(v-model="form[t.field]" outlined dense)
        span.hint {{ t.hint }}
    label.aside
      q-toggle(v-model="form.probeAside" dense)
      span
        b Probe aside
        span.hint A cooled target is tried with a prompt of its own, a few tokens long, while the request goes on to the next target. Off, the request itself is the probe, and waits on it.
    CooldownLine(:policy="form")
    .note
      q-icon(:name="symOutlinedInfo")
      span With these values a target that keeps failing cools for {{ form.backoff }}, twice that, and so on up to {{ form.probe }}, and is then tried once every {{ form.probe }} {{ form.probeAside ? 'beside' : 'by' }} whichever request comes next.

  section.sec(v-if="item.id")
    header
      h2 Used by
      span.hint {{ count(users.length, 'model') }}
    .chips
      router-link.chip.big(
        v-for="m in users"
        :key="m.id"
        :to="{ path: '/models', query: { model: m.id } }"
      ) {{ m.id }}

  SaveBar(:is-new="!item.id")
</template>

<script setup lang="ts">
import { computed } from 'vue'
import {
  symOutlinedDelete,
  symOutlinedFileCopy,
  symOutlinedInfo,
} from '@quasar/extras/material-symbols-outlined'
import CooldownLine from '@/components/CooldownLine.vue'
import NumberInput from '@/components/NumberInput.vue'
import SaveBar from '@/components/SaveBar.vue'
import StrategyPicture from '@/components/StrategyPicture.vue'
import { attempt, confirmed } from '@/attempt'
import { count } from '@/format'
import { strategies } from '@/strategies'
import { clone, config, DEFAULT_POLICY, remove, save, type Policy } from '@/stores/config'
import { edit, isHeld, store } from '@/unsaved'

const TIMES = [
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
  {
    field: 'wait',
    label: 'Wait',
    hint: 'Holds a request this long when every target is cooling or busy. Zero answers 429 at once.',
  },
  {
    field: 'firstByte',
    label: 'First byte',
    hint: 'Gives up on a target that has sent nothing, and moves to the next.',
  },
  {
    field: 'idle',
    label: 'Idle',
    hint: 'Aborts a stream that has gone silent, or a plain answer that takes this long.',
  },
] as const

// The policy to edit; one without an id is made. The form is its own copy from then on.
const props = defineProps<{ item: Policy }>()
const emit = defineEmits<{ saved: [id: string]; copy: [Policy] }>()

const form = edit(props.item)

const isDefault = computed(() => props.item.id === DEFAULT_POLICY)

const users = computed(() =>
  config.models.filter(m => (m.policy || DEFAULT_POLICY) === props.item.id)
)

async function keep() {
  let id = ''

  const send = async (sent: Policy) => (id = await save('policies', sent))
  if (await store(form, props.item.id, send, `${form.name} saved`)) emit('saved', id)
}

async function drop() {
  if (!(await confirmed(`Delete ${props.item.name}?`, 'Delete'))) return

  await attempt(() => remove('policies', props.item.id), `${props.item.name} deleted`)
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

  > span
    display: grid
    gap: 2px
</style>
