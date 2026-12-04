export function formatTimestamp(raw, unit, offset) {
  if (!/^[+-]?\d+$/.test(raw.trim())) throw new Error('时间戳应为整数。')
  const ms = Number(raw) * (unit === 's' ? 1000 : 1)
  const date = new Date(ms + offset * 60000)
  const year = date.getUTCFullYear()
  if (!Number.isSafeInteger(ms) || !Number.isFinite(year) || year < 1 || year > 9999) throw new Error('日期超出可显示范围。')
  return date.toISOString().slice(0, unit === 's' ? 19 : 23).replace('T', ' ')
}

export function parseLocalDate(raw, unit, offset) {
  const match = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})(?::(\d{2})(?:\.(\d{1,3}))?)?$/.exec(raw.trim())
  if (!match) throw new Error('请输入年-月-日和时:分:秒。')
  const iso = `${match[1]}T${match[2]}:${match[3] || '00'}.${(match[4] || '').padEnd(3, '0')}Z`
  const date = new Date(iso)
  if (!Number.isFinite(date.getTime()) || date.getUTCFullYear() < 1 || date.toISOString() !== iso) throw new Error('日期或时间无效。')
  const ms = date.getTime() - offset * 60000
  return String(unit === 's' ? Math.floor(ms / 1000) : ms)
}

const formats = { 2: ['0b', /^[01]+$/], 8: ['0o', /^[0-7]+$/], 10: ['', /^\d+$/], 16: ['0x', /^[\da-f]+$/] }
export function convertInteger(raw, base) {
  const [prefix, digits] = formats[base]
  let value = raw.trim().toLowerCase()
  const negative = value.startsWith('-')
  value = value.replace(/^[+-]/, '')
  if (prefix && value.startsWith(prefix)) value = value.slice(prefix.length)
  if (!digits.test(value)) throw new Error(`请输入有效的${base}进制整数。`)
  const number = BigInt(prefix + value)
  return negative ? -number : number
}
