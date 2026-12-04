import jsQR from 'jsqr'

export async function decodeImage(file) {
  const url = URL.createObjectURL(file)
  const image = new Image()
  try {
    image.src = url
    await image.decode().catch(() => { throw new Error('无法读取图片，请选择 PNG 或 JPEG 图片。') })
    const canvas = document.createElement('canvas')
    const context = canvas.getContext('2d', { willReadFrequently: true })
    for (const limit of [1400, 2600]) {
      const scale = Math.min(1, limit / Math.max(image.naturalWidth, image.naturalHeight))
      canvas.width = Math.max(1, Math.round(image.naturalWidth * scale))
      canvas.height = Math.max(1, Math.round(image.naturalHeight * scale))
      context.fillStyle = '#fff'
      context.fillRect(0, 0, canvas.width, canvas.height)
      context.drawImage(image, 0, 0, canvas.width, canvas.height)
      const pixels = context.getImageData(0, 0, canvas.width, canvas.height)
      const result = jsQR(pixels.data, pixels.width, pixels.height)
      if (result?.data) return result.data.trim()
      if (scale === 1) break
    }
    throw new Error('未识别出二维码，请使用清晰、完整的二维码图片。')
  } finally {
    URL.revokeObjectURL(url)
    image.removeAttribute('src')
  }
}


export function accountLabel(uri) {
  let url, label
  try {
    url = new URL(uri)
    label = decodeURIComponent(url.pathname.slice(1))
  } catch { throw new Error('图片中没有有效的验证器二维码。') }
  if (url.protocol === 'otpauth-migration:') throw new Error('这是迁移二维码，请使用「导入」添加。')
  if (url.protocol !== 'otpauth:' || url.hostname !== 'totp' || !url.searchParams.get('secret')) {
    throw new Error('请选择基于时间的验证码（TOTP）二维码。')
  }
  const issuer = url.searchParams.get('issuer')?.trim() || ''
  if (issuer && label.startsWith(`${issuer}:`)) {
    return { issuer, account: label.slice(issuer.length + 1).trim() }
  }
  const colon = label.indexOf(':')
  return {
    issuer: issuer || (colon >= 0 ? label.slice(0, colon).trim() : ''),
    account: (colon >= 0 ? label.slice(colon + 1) : label).trim()
  }
}

export function isMigration(uri) {
  try {
    const url = new URL(uri)
    return url.protocol === 'otpauth-migration:' && url.hostname === 'offline' && Boolean(url.searchParams.get('data'))
  } catch { return false }
}
