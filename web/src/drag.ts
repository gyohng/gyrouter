import type { Directive } from 'vue'

type Move = (from: number, to: number) => void

function stop(e: Event) {
  e.preventDefault()
}

// v-drag on a list whose items each have a .grip: held by it, an item goes to the place of the
// one it is let go over. By pointer events, as the browser's own dragging leaves fingers out.
export const vDrag: Directive<HTMLElement, Move> = {
  mounted(list, { value: move }) {
    list.addEventListener('pointerdown', e => {
      const grip = (e.target as Element).closest<HTMLElement>('.grip')
      if (!grip || e.button) return

      const items = [...list.children].filter(i => i.querySelector('.grip'))
      const held = items.find(i => i.contains(grip))!
      const ending = new AbortController(),
        { signal } = ending
      let over = held

      function carry({ clientX, clientY }: PointerEvent) {
        const at = document.elementFromPoint(clientX, clientY)
        const next = items.find(i => i.contains(at))
        if (!next || next === over) return

        over.classList.remove('over')
        over = next
        if (over !== held) over.classList.add('over')

        // One that shows in part comes in whole, and so the list scrolls along.
        over.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
      }

      function letGo() {
        ending.abort()
        held.classList.remove('lifted')
        over.classList.remove('over')
      }

      function drop() {
        letGo()
        if (over !== held) move(items.indexOf(held), items.indexOf(over))
      }

      held.classList.add('lifted')
      grip.setPointerCapture(e.pointerId)
      document.addEventListener('selectstart', stop, { signal })
      grip.addEventListener('pointermove', carry, { signal })
      grip.addEventListener('pointerup', drop, { signal })
      grip.addEventListener('lostpointercapture', letGo, { signal })
    })
  },
}
