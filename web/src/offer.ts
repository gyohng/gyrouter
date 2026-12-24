import { onUnmounted } from 'vue'
import { Notify } from 'quasar'
import { copy } from '@/attempt'
import { config } from '@/stores/config'

type Action = { label: string; color: string; handler: () => Promise<void> }

// A key is made to be given to somebody. The offer goes with the page, and so at signing out.
export function useOffer() {
  let withdraw = () => {}
  onUnmounted(() => withdraw())

  return (id: string, ...more: Action[]) => {
    const { name, key } = config.keys.find(k => k.id === id)!

    withdraw()
    withdraw = Notify.create({
      message: `${name || 'The key'} is ready`,
      timeout: 15_000,
      actions: [
        { label: 'Copy the key', color: 'white', handler: () => void copy(key, 'Key') },
        ...more,
      ],
    }) as () => void
  }
}
