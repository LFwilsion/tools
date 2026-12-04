export const defaultOffset = 480
export const offsets = [...new Set([...Array.from({ length: 27 }, (_, i) => (i - 12) * 60), -570, -210, 210, 270, 330, 345, 390, 525, 570, 630, 765])].sort((a, b) => a - b)

export function zoneLabel(value) {
  const mins = Math.abs(value) % 60
  return `UTC${value < 0 ? '-' : '+'}${Math.floor(Math.abs(value) / 60)}${mins ? ':' + String(mins).padStart(2, '0') : ''}`
}
