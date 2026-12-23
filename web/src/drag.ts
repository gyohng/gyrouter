import { nextTick, type Directive } from 'vue'

type Move = (from: number, to: number) => void

const GLIDE = { duration: 180, easing: 'cubic-bezier(0.2, 0, 0, 1)' }
const EDGE = 48 // px from the end of what scrolls, where it begins to

const STEPS: Record<string, number> = { ArrowUp: -1, ArrowLeft: -1, ArrowDown: 1, ArrowRight: 1 }

// glide makes a change to the places of some elements, and has each travel to its new one from
// wherever it is seen now.
async function glide(items: HTMLElement[], change: () => unknown) {
  const was = items.map(i => i.getBoundingClientRect())
  await change()

  for (const i of items) for (const a of i.getAnimations()) if (a.id === 'glide') a.cancel()
  if (matchMedia('(prefers-reduced-motion: reduce)').matches) return

  items.forEach((item, i) => {
    const { left, top } = item.getBoundingClientRect(),
      x = was[i]!.left - left,
      y = was[i]!.top - top
    if (!x && !y) return

    const from = { transform: `translate(${x}px, ${y}px)` }
    item.animate([from, { transform: 'none' }], { ...GLIDE, id: 'glide' })
  })
}

function scrollerOf(el: Element | null): Element {
  if (!el) return document.scrollingElement!

  const isScrolling = /auto|scroll/.test(getComputedStyle(el).overflowY)
  return isScrolling && el.scrollHeight > el.clientHeight ? el : scrollerOf(el.parentElement)
}

// How far a point is from a box; 0 inside it.
function distance(x: number, y: number, box: DOMRect) {
  const dx = Math.max(box.left - x, 0, x - box.right),
    dy = Math.max(box.top - y, 0, y - box.bottom)
  return Math.hypot(dx, dy)
}

// v-drag on a grid whose items each have a .grip, and say in --at which place is theirs. Held by
// the grip an item goes along, and the others make way; the arrow keys move it by one. Only
// places change until it is let go: an element that moves in the document loses the pointer. They
// go by --to, as a list drawn anew meanwhile sets --at again.
export const vDrag: Directive<HTMLElement, Move> = {
  mounted(list, { value: move }) {
    const itemsOf = () => {
      const all = [...list.children] as HTMLElement[]
      return all.filter(i => i.querySelector('.grip'))
    }

    const isHolding = () => !!list.querySelector('.lifted') // one at a time

    list.addEventListener('keydown', e => {
      const grip = (e.target as Element).closest<HTMLElement>('.grip')
      const by = STEPS[e.key]
      if (!grip || !by || isHolding()) return

      e.preventDefault()

      const items = itemsOf(),
        from = items.findIndex(i => i.contains(grip)),
        to = from + by
      if (!items[to]) return

      const step = () => (move(from, to), nextTick(() => grip.focus()))
      void glide(items, step)
    })

    list.addEventListener('pointerdown', e => {
      const grip = (e.target as Element).closest<HTMLElement>('.grip')
      if (!grip || e.button || isHolding()) return

      const items = itemsOf(),
        held = items.find(i => i.contains(grip))!,
        others = items.filter(i => i !== held),
        from = items.indexOf(held)

      const scroller = scrollerOf(list),
        ending = new AbortController(),
        { signal } = ending

      const start = held.getBoundingClientRect(),
        grabX = e.clientX - start.left,
        grabY = e.clientY - start.top

      let { clientX: x, clientY: y } = e,
        to = from,
        boxes: DOMRect[] = [], // the places as they are laid out, from the list's corner
        near = held, // the one last come to: it is not swapped with again until left
        frame = 0

      // An item's box without the way it still has to glide, or has been carried.
      function measure() {
        const { left, top } = list.getBoundingClientRect()

        boxes = items.map(i => {
          const box = i.getBoundingClientRect()
          const { e: dx, f: dy } = new DOMMatrix(getComputedStyle(i).transform)
          return new DOMRect(box.left - dx - left, box.top - dy - top, box.width, box.height)
        })
      }

      function arrange(order: HTMLElement[]) {
        order.forEach((item, at) => item.style.setProperty('--to', String(at)))
      }

      function makeWay(place: number) {
        to = place
        void glide(others, () => arrange(others.toSpliced(to, 0, held)))
        measure()
      }

      // As far as the list goes: what is carried would stretch the page for ever.
      function scroll() {
        const isPage = scroller === document.scrollingElement,
          box = isPage
            ? new DOMRect(0, 0, innerWidth, innerHeight)
            : scroller.getBoundingClientRect(),
          all = list.getBoundingClientRect()

        const up = Math.max(box.top + EDGE - y, 0),
          down = Math.max(y - box.bottom + EDGE, 0)

        if (up && all.top < box.top) scroller.scrollTop -= up / 4
        if (down && all.bottom > box.bottom) scroller.scrollTop += down / 4
      }

      function carry() {
        scroll()

        const { left, top, width, height } = list.getBoundingClientRect(),
          px = Math.min(Math.max(x - left, 0), width),
          py = Math.min(Math.max(y - top, 0), height)

        const far = boxes.map(box => distance(px, py, box)),
          next = items[far.indexOf(Math.min(...far))]!

        if (next !== near) {
          near = next
          if (next !== held) makeWay(Number(next.style.getPropertyValue('--to')))
        }

        const box = boxes[from]!
        const isColumn = boxes.every(b => b.left === box.left),
          dx = isColumn ? 0 : x - grabX - left - box.left,
          dy = y - grabY - top - box.top
        held.style.transform = `translate(${dx}px, ${dy}px)`

        frame = requestAnimationFrame(carry)
      }

      // Let go where it began, or given up, nothing is said of it.
      function letGo(isGivenUp: boolean) {
        ending.abort()
        cancelAnimationFrame(frame)

        void glide(items, () => {
          held.classList.remove('lifted')
          held.style.transform = ''
          for (const i of items) i.style.removeProperty('--to')

          if (isGivenUp || to === from) return

          move(from, to)
          return nextTick()
        })
      }

      function follow(e: PointerEvent) {
        x = e.clientX
        y = e.clientY
      }

      function giveUp(e: KeyboardEvent) {
        if (e.key === 'Escape') letGo(true)
      }

      arrange(items)
      measure()
      held.classList.add('lifted')
      grip.setPointerCapture(e.pointerId)
      frame = requestAnimationFrame(carry)

      document.addEventListener('selectstart', e => e.preventDefault(), { signal })
      document.addEventListener('keydown', giveUp, { signal })
      grip.addEventListener('pointermove', follow, { signal })
      grip.addEventListener('pointerup', () => letGo(false), { signal })
      grip.addEventListener('lostpointercapture', () => letGo(true), { signal })
    })
  },
}
