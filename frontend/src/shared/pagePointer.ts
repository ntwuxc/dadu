export interface PointerPosition {
  x: number
  y: number
}

export interface PagePointer extends PointerPosition {
  anchor?: PointerPosition & { id: string }
}

export function isPointerPosition(point: PointerPosition): boolean {
  return point.x >= 0 && point.x <= 1 && point.y >= 0 && point.y <= 1
}
