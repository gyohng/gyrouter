<template lang="pug">
section.sec
  header
    h2 Version
    span.hint(v-if="isInstalling") Installing. It goes on if you leave this page.
    span.hint(v-else-if="!version") {{ failure || 'Asking' }}
    span.hint(v-else) {{ said }}
    q-btn.push.small(
      v-if="version && !isLatest && !isStuck"
      :label="version.installed ? 'Update' : 'Install'"
      title="Installs the latest version in this credential's home"
      :loading="isInstalling"
      @click="update"
    )
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { attempt } from '@/attempt'
import { install, versionOf, type Version } from '@/clis'
import { state } from '@/stores/state'

// Which version of its CLI a credential runs, and the latest at a click.
const props = defineProps<{ credential: string; installer: string }>()

const version = ref<Version>(),
  failure = ref(''),
  isInstalling = ref(false)

const isStuck = computed(() => state.lacking.includes(props.installer))

const isLatest = computed(() => {
  const { installed, latest } = version.value!
  return !!installed && installed === latest
})

const said = computed(() => {
  const { installed, latest, isOwn } = version.value!
  if (!installed && isStuck.value)
    return `Not installed. That takes ${props.installer}, which is not here.`
  if (!installed) return latest ? `Not installed. The latest is ${latest}.` : 'Not installed.'

  const whose = isOwn ? '' : ', from outside its home'
  if (isLatest.value) return `${installed}${whose}, the latest`
  return `${installed}${whose}${latest ? `. ${latest} is out.` : ''}`
})

async function update() {
  isInstalling.value = true

  await attempt(async () => {
    version.value = await install(props.credential)
  })

  isInstalling.value = false
}

onMounted(async () => {
  try {
    version.value = await versionOf(props.credential)
  } catch (e) {
    failure.value = (e as Error).message
  }
})
</script>
