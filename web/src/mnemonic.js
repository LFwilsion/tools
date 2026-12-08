const encoder = new TextEncoder()
const decoder = new TextDecoder('utf-8', { fatal: true })
const version = 'tools-mnemonic-v1'

function validateWords(words) {
  if (!Array.isArray(words) || !words.length || words.length > 128) throw new Error('请粘贴 1 至 128 个词。')
  for (const [i, word] of words.entries()) {
    if (typeof word !== 'string' || !word || /[\s\p{Cc}\p{Cf}]/u.test(word) || encoder.encode(word).length > 256) throw new Error(`请核对第 ${i + 1} 个词，单词过长或含有空白、不可见字符。`)
  }
  return words
}

export function parsePastedWords(text) {
  if (typeof text !== 'string' || text.length > 65536) throw new Error('请检查粘贴内容的长度。')
  const tokens = text.trim().split(/\s+/u)
  // Some platforms copy the position as a separate token, others join it to the word.
  const marker = /^(\d+)(?:[.)、）:：．](.*)|$)/u
  if (!tokens.some(token => marker.test(token))) return validateWords(tokens)
  const words = []
  for (let i = 0; i < tokens.length; i++) {
    const match = marker.exec(tokens[i])
    const position = words.length + 1
    if (!match || Number(match[1]) !== position) throw new Error(`请核对第 ${position} 个位置的编号，有缺号、重号或顺序不一致。`)
    const word = match[2] || tokens[++i]
    if (!word || marker.test(word)) throw new Error(`第 ${position} 个位置缺少单词。`)
    words.push(word)
  }
  return validateWords(words)
}

export function parseOcrWords(text, count) {
  const words = parsePastedWords(text)
  if (words.length !== count || words.some(word => !/^[a-z]+$/i.test(word))) {
    throw new Error('识别结果与设定词数不符，或有无法确认的字符。')
  }
  return words
}

function toBase64(bytes) {
  return btoa(Array.from(new Uint8Array(bytes), byte => String.fromCharCode(byte)).join(''))
}
function fromBase64(text) {
  return Uint8Array.from(atob(text), char => char.charCodeAt(0))
}
const aes = { name: 'AES-GCM', length: 256 }
const entryUsages = ['encrypt', 'decrypt']

async function deriveKey(password, salt, usages, extractable = false) {
  if (!globalThis.crypto?.subtle) throw new Error('助记词解锁需要通过 localhost 或 HTTPS 访问。')
  const material = await crypto.subtle.importKey('raw', encoder.encode(password), 'PBKDF2', false, ['deriveKey'])
  return crypto.subtle.deriveKey({ name: 'PBKDF2', hash: 'SHA-256', iterations: 600000, salt }, material, aes, extractable, usages)
}
async function seal(key, context, text) {
  const iv = crypto.getRandomValues(new Uint8Array(12))
  const ciphertext = await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: encoder.encode(context) }, key, encoder.encode(text))
  return { iv: toBase64(iv), ciphertext: toBase64(ciphertext) }
}
async function open(key, context, sealed) {
  const raw = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: fromBase64(sealed.iv), additionalData: encoder.encode(context) }, key, fromBase64(sealed.ciphertext))
  return decoder.decode(raw)
}
export function isMnemonicPin(pin) {
  return typeof pin === 'string' && pin.length === 6 && /^[0-9]+$/.test(pin)
}
function requirePin(pin) {
  if (!isMnemonicPin(pin)) throw new Error('PIN 码必须是 6 位数字。')
}
function wrapParams(iv) {
  return { name: 'AES-GCM', iv, additionalData: encoder.encode('tools-mnemonic-pin-v1') }
}
async function protectEntryKey(pin, entryKey) {
  const salt = crypto.getRandomValues(new Uint8Array(16)), iv = crypto.getRandomValues(new Uint8Array(12))
  const wrappingKey = await deriveKey(pin, salt, ['wrapKey', 'unwrapKey'])
  const wrapped = await crypto.subtle.wrapKey('raw', entryKey, wrappingKey, wrapParams(iv))
  const key = await crypto.subtle.unwrapKey('raw', wrapped, wrappingKey, wrapParams(iv), aes, false, entryUsages)
  return { key, config: { mode: 'pin', salt: toBase64(salt), iv: toBase64(iv), ciphertext: toBase64(wrapped) } }
}
export async function createMnemonicKey(pin) {
  requirePin(pin)
  if (!globalThis.crypto?.subtle) throw new Error('助记词解锁需要通过 localhost 或 HTTPS 访问。')
  const entryKey = await crypto.subtle.generateKey(aes, true, entryUsages)
  return protectEntryKey(pin, entryKey)
}
export async function unlockMnemonicKey(pin, config) {
  requirePin(pin)
  if (config.mode !== 'pin') throw new Error('请先用原独立密码设置 PIN 码。')
  const wrappingKey = await deriveKey(pin, fromBase64(config.salt), ['unwrapKey'])
  try {
    return await crypto.subtle.unwrapKey('raw', fromBase64(config.ciphertext), wrappingKey, wrapParams(fromBase64(config.iv)), aes, false, entryUsages)
  } catch { throw new Error('PIN 码不正确或助记词库无法解锁。') }
}
export async function migrateMnemonicKey(oldPassword, pin, config) {
  requirePin(pin)
  if (config.mode === 'pin') throw new Error('助记词库已设置 PIN 码。')
  const entryKey = await deriveKey(oldPassword, fromBase64(config.salt), entryUsages, true)
  try {
    if (await open(entryKey, 'setup', config) !== version) throw new Error()
  } catch { throw new Error('原独立密码不正确或助记词库无法解锁。') }
  return protectEntryKey(pin, entryKey)
}
function entryContext({ id, platform, account, count }) {
  return JSON.stringify([version, id, platform, account, count])
}
function validateImage(image) {
  if (image == null) return null
  const signatures = { 'image/png': /^iVBORw0KGgo/, 'image/jpeg': /^\/9j\//, 'image/webp': /^UklGR/ }
  if (!signatures[image.type] || typeof image.data !== 'string' || image.data.length > 174764 || !/^[A-Za-z0-9+/]*={0,2}$/.test(image.data) || !signatures[image.type].test(image.data)) throw new Error('原图仅支持不超过 128 KiB 的 PNG、JPEG、WebP。')
  if (fromBase64(image.data).length > 131072) throw new Error('原图不能超过 128 KiB。')
  return { type: image.type, data: image.data }
}
export async function encryptWords(key, entry, words, image = null) {
  validateWords(words)
  if (words.length !== entry.count) throw new Error('词数不一致，请重新核对。')
  const original = validateImage(image)
  return seal(key, entryContext(entry), JSON.stringify(original ? { words, image: original } : words))
}
export async function decryptWords(key, entry, sealed) {
  return (await decryptMnemonic(key, entry, sealed)).words
}
export async function decryptMnemonic(key, entry, sealed) {
  try {
    const payload = JSON.parse(await open(key, entryContext(entry), sealed))
    const words = validateWords(Array.isArray(payload) ? payload : payload.words)
    const image = validateImage(Array.isArray(payload) ? null : payload.image)
    if (words.length !== entry.count) throw new Error()
    return { words, image }
  } catch { throw new Error('无法验证本条助记词，请检查记录是否完整。') }
}

// Draw directly to a local canvas. Wrap long tokens instead of shrinking or truncating them.
export async function mnemonicPng(words, platform = '', account = '') {
  validateWords(words)
  const canvas = document.createElement('canvas')
  const ctx = canvas.getContext('2d')
  const margin = 28, width = 320, gap = 12, lineHeight = 30
  const gridWidth = width * 3 + gap * 2
  const wordFont = '500 22px sans-serif'
  function wrap(text, maxWidth) {
    const lines = []
    let line = ''
    for (const char of text) {
      if (line && ctx.measureText(line + char).width > maxWidth) { lines.push(line); line = '' }
      line += char
    }
    lines.push(line)
    return lines
  }
  ctx.font = wordFont
  const header = platform || account ? wrap([platform, account].filter(Boolean).join(' · '), gridWidth) : []
  const rows = []
  for (let i = 0; i < words.length; i += 3) {
    const cells = words.slice(i, i + 3).map(word => wrap(word, width - 72))
    rows.push({ cells, height: 28 + Math.max(...cells.map(lines => lines.length)) * lineHeight })
  }
  canvas.width = margin * 2 + gridWidth
  canvas.height = margin * 2 + (header.length ? header.length * lineHeight + gap : 0) + rows.reduce((height, row) => height + row.height + gap, -gap)
  try {
    ctx.fillStyle = '#ffffff'; ctx.fillRect(0, 0, canvas.width, canvas.height)
    ctx.textBaseline = 'top'; ctx.font = wordFont; ctx.fillStyle = '#25352b'
    let y = margin
    for (const line of header) { ctx.fillText(line, margin, y); y += lineHeight }
    if (header.length) y += gap
    let position = 1
    for (const { cells, height } of rows) {
      cells.forEach((lines, col) => {
        const x = margin + col * (width + gap)
        ctx.fillStyle = '#f6f8f6'; ctx.fillRect(x, y, width, height)
        ctx.font = '17px sans-serif'; ctx.fillStyle = '#647469'; ctx.fillText(String(position++), x + 12, y + 17)
        ctx.font = wordFont; ctx.fillStyle = '#17251b'
        lines.forEach((line, i) => ctx.fillText(line, x + 54, y + 14 + i * lineHeight))
      })
      y += height + gap
    }
    return await new Promise((resolve, reject) => canvas.toBlob(blob => blob ? resolve(blob) : reject(new Error('图片生成失败。')), 'image/png'))
  } finally { canvas.width = canvas.height = 0 }
}
