import QRCode from 'qrcode'
import { zipSync } from 'fflate'

export async function qrPng(uri) {
  const canvas = document.createElement('canvas')
  try {
    const options = { margin: 4, scale: 6 }
    try {
      await QRCode.toCanvas(canvas, uri, { ...options, errorCorrectionLevel: 'M' })
    } catch {
      // Dense migration pages may only fit at the lower error correction level.
      await QRCode.toCanvas(canvas, uri, { ...options, errorCorrectionLevel: 'L' })
    }
    return await new Promise((resolve, reject) => canvas.toBlob(blob => blob ? resolve(blob) : reject(new Error()), 'image/png'))
  } finally {
    canvas.width = canvas.height = 0
  }
}

export function pngFilename(format, index, count) {
  const number = String(index + 1).padStart(Math.max(3, String(count).length), '0')
  return `authenticator-${format}-${number}.png`
}

export async function zipPages(pages, format, active) {
  const files = {}
  for (const [index, page] of pages.entries()) {
    if (!active()) return
    const png = await qrPng(page.uri)
    files[pngFilename(format, index, pages.length)] = new Uint8Array(await png.arrayBuffer())
  }
  if (active()) return new Blob([zipSync(files, { level: 0 })], { type: 'application/zip' })
}
