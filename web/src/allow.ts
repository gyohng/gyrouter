import { undoably } from '@/erase'
import { allowing, save, type Key } from '@/stores/config'

// allow lets a key use one more model.
export function allow(was: Key, model: string) {
  const swap = async () => {
    await save('keys', allowing(was, model)!)
    return async () => void (await save('keys', was))
  }

  return undoably(swap, `${was.name} may use ${model}`, `${was.name} may not use ${model}`)
}
