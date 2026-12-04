import { onMounted, onUnmounted, ref } from 'vue'

const epoch = Date.now() - performance.now()
export const now = () => Math.max(Date.now(), epoch + performance.now())

async function request(path, method = 'GET', body, signal) {
  const options = { method, signal, cache: 'no-store', credentials: 'same-origin', redirect: 'error' }
  if (body !== undefined) {
    options.headers = { 'Content-Type': 'application/json' }
    options.body = JSON.stringify(body)
  }
  const response = await fetch(`/api${path}`, options)
  const result = await response.json().catch(() => ({}))
  if (!response.ok) {
    const error = new Error(result.error || `请求失败（${response.status}）`)
    error.status = response.status
    throw error
  }
  return result
}

export function useSession() {
  const state = ref('checking'), message = ref(''), busy = ref(false)
  let deadline, timer, checking = false
  let controller = new AbortController()

  function clear(reason = '') {
    controller.abort()
    controller = new AbortController()
    checking = false
    state.value = 'locked'
    message.value = reason
  }

  function valid() {
    if (state.value === 'open' && now() >= deadline) clear('会话已过期，请重新登录。')
    return state.value === 'open'
  }

  async function api(path, method, body) {
    const { signal } = controller
    if (!valid()) throw new Error('请重新登录。')
    try {
      const result = await request(path, method, body, signal)
      if (!valid() || signal.aborted) throw new Error('请重新登录。')
      return result
    } catch (err) {
      if (err.status === 401 && !signal.aborted) clear('会话已过期，请重新登录。')
      throw err
    }
  }

  async function open() {
    const start = now(), { signal } = controller
    const info = await request('/session', 'GET', undefined, signal)
    if (signal.aborted) return
    if (!info.authenticated) return clear()
    const remaining = info.expiresAt - info.serverTime
    if (!Number.isFinite(remaining) || remaining <= 0) return clear('会话已过期，请重新登录。')
    deadline = start + remaining
    state.value = 'open'
    message.value = ''
    valid()
  }

  async function unlock(username, password) {
    if (busy.value) return
    busy.value = true
    message.value = ''
    try {
      await request('/login', 'POST', { username, password })
      await open()
    } catch (err) { clear(err.message) }
    finally { busy.value = false }
  }

  async function lock() {
    if (busy.value) return
    clear()
    busy.value = true
    try { await request('/logout', 'POST', {}) }
    catch (err) { if (err.status !== 401) message.value = `服务器未能确认退出，请重新登录。${err.message}` }
    finally { busy.value = false }
  }

  async function checkSession() {
    if (!valid() || document.hidden || checking) return
    checking = true
    const { signal } = controller
    try {
      const info = await api('/session')
      if (!info.authenticated) clear('会话已过期，请重新登录。')
    } catch { /* The local deadline also applies offline. */ }
    finally { if (!signal.aborted) checking = false }
  }

  let nextCheck = 0
  onMounted(async () => {
    document.addEventListener('visibilitychange', checkSession)
    window.addEventListener('pageshow', checkSession)
    timer = setInterval(() => {
      if (valid() && now() >= nextCheck && !document.hidden) {
        nextCheck = now() + 10000
        void checkSession()
      }
    }, 200)
    try { await open() } catch (err) { clear(err.message) }
  })
  onUnmounted(() => {
    controller.abort()
    clearInterval(timer)
    document.removeEventListener('visibilitychange', checkSession)
    window.removeEventListener('pageshow', checkSession)
  })
  return { state, busy, message, valid, api, unlock, lock }
}
