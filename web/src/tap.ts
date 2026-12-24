// A finger held on a chart reads its figures, and opens nothing as it lets go.
const HOLD = 300 // ms
let touched = Infinity

export function press(e: PointerEvent) {
  touched = e.pointerType === 'touch' ? e.timeStamp : Infinity
}

// The second click of a double one would open what the first led to.
export function isTap(e: MouseEvent) {
  return e.detail < 2 && e.timeStamp - touched < HOLD
}
