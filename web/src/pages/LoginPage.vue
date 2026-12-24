<template lang="pug">
main.login
  GyroMark.halo(:size="760" bare)

  q-form.box.signin(@submit="enter")
    .lane
      GyroMark(:size="32")
      span.wordmark gyrouter

    label.field
      span.label Password
      q-input(
        ref="field"
        v-model="password"
        :class="{ mono: isShown }"
        :type="isShown ? 'text' : 'password'"
        :error="!!refusal"
        :error-message="refusal"
        autocomplete="current-password"
        hide-bottom-space
        outlined
        dense
        autofocus
      )
        template(#append)
          q-btn.icon.small(
            flat
            :icon="isShown ? symOutlinedVisibilityOff : symOutlinedVisibility"
            :aria-label="isShown ? 'Hide the password' : 'Show the password'"
            @click="isShown = !isShown"
          )

    q-btn(type="submit" color="dark" label="Sign in" :loading="isBusy")
    p.hint First time here? The password is what GYROUTER_PASSWORD was at the very first start, or was printed to the server log then.

  footer.dim {{ host }}
</template>

<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { loadRouteLocation, useRouter } from 'vue-router'
import type { QInput } from 'quasar'
import {
  symOutlinedVisibility,
  symOutlinedVisibilityOff,
} from '@quasar/extras/material-symbols-outlined'
import GyroMark from '@/components/GyroMark.vue'
import { asked, signIn } from '@/stores/session'

const router = useRouter()

const host = location.host
const password = ref(''),
  refusal = ref(''),
  isShown = ref(false),
  isBusy = ref(false)

const field = useTemplateRef<QInput>('field')

async function enter() {
  isBusy.value = true

  try {
    await signIn(password.value)
    await router.replace(asked.page)
    asked.page = '/'
  } catch (e) {
    refusal.value = (e as Error).message
    field.value!.select()
  } finally {
    isBusy.value = false
  }
}

// The page asked for is fetched while the password is typed.
onMounted(() => void loadRouteLocation(router.resolve(asked.page)).catch(() => {}))

document.title = 'Sign in · gyrouter'
</script>

<style lang="sass" scoped>
.login
  position: relative
  display: grid
  place-items: center
  min-height: 100dvh
  overflow: hidden

  > *
    grid-area: 1 / 1

// larger than a phone, and no part of its layout
.halo
  position: absolute
  color: var(--line-strong)

  :deep(*)
    stroke-width: 1
    vector-effect: non-scaling-stroke

.signin
  position: relative
  display: grid
  gap: 20px
  width: 360px
  max-width: calc(100vw - 32px)
  padding: 32px
  box-shadow: var(--shadow)

// said in the gap above the button, so that the card stays where it is
.field:has(.q-field--error)
  margin-bottom: -15px

.field :deep(.q-field__bottom)
  min-height: 0
  padding: 4px 0 0

  .q-field__messages > div::first-letter
    text-transform: uppercase

.wordmark
  font-size: 24px
  line-height: 32px

footer
  align-self: end
  padding: 24px
</style>
