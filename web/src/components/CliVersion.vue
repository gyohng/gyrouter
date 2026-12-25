<template lang="pug">
section.sec
  header
    h2 Version
    span.hint(v-if="isInstalling") Installing. It goes on if you leave this page.
    span.hint(v-else-if="!version") {{ failure || 'Asking' }}
    span.hint(v-else) {{ said }}
    q-btn.push.small(
      v-if="version && !isLatest"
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

// Which version of its CLI a credential runs, and the latest at a click.
const props = defineProps<{ credential: string }>()
const emit = defineEmits<{ installed: [] }>()

const version = ref<Version>(),
  failure = ref(''),
  isInstalling = ref(false)

const isLatest = computed(() => {
  const { installed, latest } = version.value!
  return !!installed && installed === latest
})

const said = computed(() => {
  const { installed, latest, isOwn } = version.value!
  if (!installed) return latest ? `Not installed. The latest is ${latest}.` : 'Not installed.'

  const whose = isOwn ? '' : ', from outside its home'
  if (isLatest.value) return `${installed}${whose}, the latest`
  return `${installed}${whose}${latest ? `. ${latest} is out.` : ''}`
})

async function update() {
  isInstalling.value = true

  const isDone = await attempt(async () => {
    version.value = await install(props.credential)
  })

  isInstalling.value = false
  if (isDone) emit('installed')
}

onMounted(async () => {
  try {
    version.value = await versionOf(props.credential)
  } catch (e) {
    failure.value = (e as Error).message
  }
})
</script>
