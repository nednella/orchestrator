import type { Point } from './useFloatingAt'

type Size = { width: number; height: number }

const EDGE_PX = 4

// floatingPlace is the top left corner of a popup opened at a point, kept inside the window. It opens down and to the
// right, and above the point when it would run off the bottom. With above it opens up and to the left.
export function floatingPlace(at: Point, popup: Size, view: Size, above = false): Point {
  const left = above ? at.x - popup.width : at.x
  const fitsBelow = !above && at.y + popup.height <= view.height - EDGE_PX
  return {
    x: Math.max(EDGE_PX, Math.min(left, view.width - popup.width - EDGE_PX)),
    y: fitsBelow ? at.y : Math.max(EDGE_PX, at.y - popup.height),
  }
}
