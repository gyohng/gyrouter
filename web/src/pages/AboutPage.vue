<template lang="pug">
q-page.page
  PageBar(title="About")

  .about
    GyroMark(:size="72")
    h2.wordmark gyrouter
    p.lead One address for every model you have, and it keeps its balance: when one account runs out, the next one answers.

    p Made with care by George Yohng, whose home page has more to find: audio tools and other software, articles, pictures and music. Come and have a look around.

    .lane.justify-center
      q-btn(
        label="www.yohng.com"
        href="https://www.yohng.com/"
        target="_blank"
        rel="noopener"
        :icon="symOutlinedHome"
      )
      q-btn(
        label="gyrouter on GitHub"
        href="https://github.com/gyohng/gyrouter"
        target="_blank"
        rel="noopener"
        :icon="symOutlinedCode"
      )

    section.build(aria-label="This instance")
      InstanceFacts(:here="here")

    p.hint © 2026 George Yohng
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { symOutlinedCode, symOutlinedHome } from '@quasar/extras/material-symbols-outlined'
import GyroMark from '@/components/GyroMark.vue'
import InstanceFacts from '@/components/InstanceFacts.vue'
import PageBar from '@/components/PageBar.vue'
import { attempt } from '@/attempt'
import { instance, type Instance } from '@/stores/state'

const here = ref<Instance>()

void attempt(async () => {
  here.value = await instance()
})
</script>

<style lang="sass" scoped>
.about
  display: grid
  justify-items: center
  align-content: start
  gap: 16px
  width: min(560px, 100%)
  margin: 0 auto
  padding: 8vh 20px 40px
  text-align: center

  p
    margin: 0

.wordmark
  font-size: 28px
  line-height: 32px

.lead
  font-size: 16px
  line-height: 24px

.build
  width: 100%
  margin-top: 16px
  padding: 16px 20px
  border: 1px solid var(--line)
  border-radius: var(--radius)
  background: var(--white)
  text-align: left
</style>
