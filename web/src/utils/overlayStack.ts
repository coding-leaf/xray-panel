const overlayStack: string[] = []
let savedBodyOverflow: string | null = null

export const pushOverlay = (id: string) => {
  if (overlayStack.includes(id)) return
  if (overlayStack.length === 0 && typeof document !== 'undefined') {
    savedBodyOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
  }
  overlayStack.push(id)
}

export const popOverlay = (id: string) => {
  const idx = overlayStack.lastIndexOf(id)
  if (idx === -1) return
  overlayStack.splice(idx, 1)
  if (overlayStack.length === 0 && typeof document !== 'undefined') {
    document.body.style.overflow = savedBodyOverflow ?? ''
    savedBodyOverflow = null
  }
}

export const isTopOverlay = (id: string): boolean =>
  overlayStack.length > 0 && overlayStack[overlayStack.length - 1] === id
