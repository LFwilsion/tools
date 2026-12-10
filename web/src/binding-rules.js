export const ruleModes = { site: '整站', exact: '精确页面', prefix: '路由前缀' }
export const maxRules = 64

function website(value) {
  const text = value.trim()
  const authority = /^https?:\/\/([^/?#]+)/i.exec(text)?.[1]
  if (!authority || /[@*%]/.test(authority) || /[\\\t\r\n]/.test(text)) return null
  try {
    const url = new URL(text)
    const host = url.hostname
    const loopback = ['localhost', '[::1]'].includes(host) || /^127(?:\.\d{1,3}){3}$/.test(host)
    return url.protocol === 'https:' || (url.protocol === 'http:' && loopback) ? url : null
  } catch { return null }
}

export function quickOrigin(value) { return website(value)?.origin || null }

export function privateBackupURLs(text) {
  JSON.parse(text) // Verify JSON syntax before examining individual string tokens.
  // Inspect each original URL, including shadowed duplicate keys. Forward the
  // unchanged file so the server can still reject duplicate or unknown fields.
  const tokens = /("(?:[^"\\]|\\.)*")\s*:\s*("(?:[^"\\]|\\.)*")|"(?:[^"\\]|\\.)*"/g
  for (const [, key, value] of text.matchAll(tokens)) {
    if (!key || JSON.parse(key).toLowerCase() !== 'url') continue
    const url = JSON.parse(value)
    if (url.includes('?') || /#(?!\/)/.test(url) || !ruleURL(url, 'exact')) return false
  }
  return true
}

export function ruleURL(value, mode) {
  const url = website(value)
  if (!url) return null
  if (mode === 'site') return url.origin.length <= 2048 ? url.origin : null
  const hash = url.hash.startsWith('#/') ? url.hash.slice(1).split('?')[0] : ''
  try {
    for (const path of [url.pathname, hash]) {
      if (path.includes('//')) return null
      for (const part of path.split('/')) {
        const segment = decodeURIComponent(part)
        if (/[/\\?#%\p{Cc}]/u.test(segment) || segment === '.' || segment === '..') return null
      }
    }
    const result = url.origin + url.pathname + (hash ? `#${hash}` : '')
    return result.length <= 2048 ? result : null
  } catch { return null }
}
