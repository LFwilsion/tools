<script setup>
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { Copy, RefreshCw, Search } from 'lucide-vue-next'

const props = defineProps({ api: { type: Function, required: true } })
const input = ref(''), result = ref(null), loading = ref(false), error = ref(''), feedback = ref(''), copyError = ref('')
let active = true, queryGeneration = 0
async function lookup(value = input.value) {
  const address = value.trim()
  if (!address) return
  input.value = address
  const current = ++queryGeneration
  loading.value = true
  result.value = null
  error.value = ''
  try {
    const data = await props.api('/ip?address=' + encodeURIComponent(address))
    if (active && current === queryGeneration) result.value = data
  } catch (err) {
    if (active && current === queryGeneration) error.value = err.message || '查询失败，请稍后重试。'
  } finally {
    if (active && current === queryGeneration) loading.value = false
  }
}
async function copy(address) {
  feedback.value = ''
  copyError.value = ''
  try {
    await navigator.clipboard.writeText(address.ip)
    if (active) feedback.value = `${address.type} 已复制`
  } catch {
    if (active) copyError.value = '复制失败，请手动选择地址复制。'
  }
}
const display = value => (typeof value === 'string' && value.trim()) || (typeof value === 'number' && Number.isFinite(value)) ? String(value) : '—'
const scopeLabels = { public: '公网地址', global: '公网地址', private: '私有地址', local: '本地地址', loopback: '回环地址', 'link-local': '链路本地地址', link_local: '链路本地地址', multicast: '组播地址', unspecified: '未指定地址', reserved: '保留地址', documentation: '文档示例地址', shared: '共享地址', 'shared-address': '共享地址', broadcast: '广播地址' }
const scopeKey = computed(() => String(result.value?.scope || '').toLowerCase())
const special = computed(() => Boolean(scopeKey.value) && !['public', 'global', '公网', '公网地址'].includes(scopeKey.value))
const fields = computed(() => [
  ['IP 地址', result.value?.ip], ['地址类型', result.value?.type], ['地址范围', scopeLabels[scopeKey.value] || result.value?.scope],
  ...[['国家 / 地区', 'country'], ['省份 / 区域', 'region'], ['城市', 'city'], ['运营商', 'isp'], ['组织', 'organization'], ['ASN', 'asn'], ['时区', 'timezone']].map(([label, key]) => [label, special.value ? null : result.value?.[key]]),
])
const source = computed(() => {
  const value = result.value?.source
  if (value === 'local') return '本地地址分类'
  return value === 'ipwho.is' ? 'IP 归属地服务（ipwho.is）' : value ? `归属地数据服务（${display(value)}）` : '—'
})
const queriedAt = computed(() => {
  const value = result.value?.queriedAt
  if (value === null || value === undefined || value === '') return '—'
  const numeric = typeof value === 'number' || /^\d+(\.\d+)?$/.test(value) ? Number(value) : null
  const date = new Date(numeric === null ? value : numeric < 1e12 ? numeric * 1000 : numeric)
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('zh-CN', { hour12: false })
})
const addresses = reactive(['IPv4', 'IPv6'].map(type => ({ type, ip: '', source: '', loading: false, error: '' })))
const providers = {
  IPv4: [['ident.me', 'https://4.ident.me/'], ['IP.SB', 'https://api-ipv4.ip.sb/ip']],
  IPv6: [['ident.me', 'https://6.ident.me/'], ['IP.SB', 'https://api-ipv6.ip.sb/ip']],
}
function validAddress(ip, type) {
  if (ip.length > 45) return false
  if (type === 'IPv4') return /^(0|[1-9]\d{0,2})(\.(0|[1-9]\d{0,2})){3}$/.test(ip) && ip.split('.').every(n => +n <= 255)
  if (!/^[0-9a-fA-F:.]+$/.test(ip) || !ip.includes(':')) return false
  try { return new URL(`http://[${ip}]/`).hostname.startsWith('[') } catch { return false }
}
let generation = 0
const controllers = new Set()
function stopDetection() {
  generation++
  for (const controller of controllers) controller.abort()
  controllers.clear()
}
function refresh() {
  stopDetection()
  feedback.value = ''
  copyError.value = ''
  const current = generation
  for (const address of addresses) void detect(address, current)
}
async function readAddress(response, controller) {
  const reader = response.body?.getReader()
  if (!reader) throw new Error('响应无法流式读取')
  const cancel = () => { void reader.cancel().catch(() => {}) }
  controller.signal.addEventListener('abort', cancel, { once: true })
  const bytes = new Uint8Array(256)
  let size = 0
  try {
    if (controller.signal.aborted) { cancel(); throw new Error('检测已取消') }
    while (true) {
      const { done, value } = await reader.read()
      if (controller.signal.aborted) throw new Error('检测已取消')
      if (done) return new TextDecoder('utf-8', { fatal: true }).decode(bytes.subarray(0, size)).trim()
      if (size + value.byteLength > bytes.length) throw new Error('响应过大')
      bytes.set(value, size)
      size += value.byteLength
    }
  } catch (error) {
    controller.abort()
    throw error
  } finally {
    controller.signal.removeEventListener('abort', cancel)
    reader.releaseLock()
  }
}
async function detect(address, current) {
  address.loading = true
  address.ip = ''
  address.source = ''
  address.error = ''
  for (const [name, url] of providers[address.type]) {
    if (!active || current !== generation) return
    const controller = new AbortController()
    controllers.add(controller)
    const timer = setTimeout(() => controller.abort(), 6000)
    try {
      const response = await fetch(url, { signal: controller.signal, credentials: 'omit', referrerPolicy: 'no-referrer', cache: 'no-store', redirect: 'error' })
      if (!response.ok) {
        controller.abort()
        void response.body?.cancel().catch(() => {})
        throw new Error('检测失败')
      }
      const ip = await readAddress(response, controller)
      if (!validAddress(ip, address.type)) throw new Error('响应无效')
      if (active && current === generation) {
        address.ip = ip
        address.source = name
        address.loading = false
      }
      return
    } catch { /* Try the next fixed provider, unless this detection was cancelled. */ }
    finally {
      controller.abort()
      clearTimeout(timer)
      controllers.delete(controller)
    }
  }
  if (active && current === generation) {
    address.error = `${address.type} 暂未检测成功，可稍后重试；无法据此判断网络是否支持该协议。`
    address.loading = false
  }
}
onMounted(refresh)
onUnmounted(() => { active = false; queryGeneration++; stopDetection() })
</script>

<template>
  <div class="workspace ip-tool">
    <section class="ip-card" aria-labelledby="current-ip-title">
      <header><h2 id="current-ip-title">当前公网 IP</h2><button class="button secondary" @click="refresh"><RefreshCw :size="16" />刷新</button></header>
      <div v-for="address in addresses" :key="address.type" class="ip-row" :aria-label="address.type">
        <span class="ip-version">{{ address.type }}</span>
        <span v-if="address.loading" class="ip-muted" role="status">检测中…</span>
        <span v-else-if="address.error" class="ip-muted" role="alert">{{ address.error }}</span>
        <div v-else class="ip-address"><span>{{ address.ip }}</span><div class="ip-muted">来源：{{ address.source }}</div></div>
        <div v-if="address.ip" class="ip-actions">
          <button class="button secondary" :aria-label="`复制 ${address.type}`" @click="copy(address)"><Copy :size="15" />复制</button>
          <button class="button secondary" :aria-label="`查看 ${address.type} 详情`" @click="lookup(address.ip)">查看详情</button>
        </div>
      </div>
      <p v-if="feedback" class="ip-muted" role="status">{{ feedback }}</p>
      <p v-if="copyError" class="error" role="alert">{{ copyError }}</p>
      <p class="ip-muted">由浏览器直接检测当前网络出口地址，代理或 VPN 可能影响结果。</p>
    </section>
    <section class="ip-card" aria-labelledby="ip-query-title">
      <h2 id="ip-query-title">IP 查询</h2>
      <form @submit.prevent="lookup()">
        <div class="field"><label for="ip-address">IP 地址</label><input id="ip-address" v-model="input" placeholder="输入 IPv4 或 IPv6 地址" autocomplete="off" autocapitalize="none" spellcheck="false" /></div>
        <button class="button primary" type="submit" :disabled="!input.trim()"><Search :size="16" />查询</button>
      </form>
      <p v-if="loading" class="ip-muted" role="status">正在查询…</p>
      <p v-else-if="error" class="error" role="alert">{{ error }}</p>
      <template v-else-if="result">
        <p v-if="special" class="ip-muted">此地址属于私有、本地或特殊用途范围，不提供公网归属地。</p>
        <dl><div v-for="[label, value] in fields" :key="label"><dt>{{ label }}</dt><dd>{{ display(value) }}</dd></div></dl>
        <p class="ip-muted ip-source">数据来源：{{ source }} · 查询时间：{{ queriedAt }}</p>
      </template>
      <p v-else class="ip-muted">输入地址或选择上方「查看详情」开始查询。</p>
    </section>
    <footer class="ip-muted">隐私提示：公网 IP 检测会连接第三方 ident.me 服务，失败时尝试 IP.SB；公网地址查询会由服务器发送至第三方归属地服务。本页面不保存查询记录。地理位置仅为近似参考，无法定位具体个人或住址。</footer>
  </div>
</template>

<style scoped>
.ip-tool { display: grid; gap: 24px; }
.ip-card { min-width: 0; padding: 26px; background: #fff; border: 1px solid var(--line); border-radius: 14px; }
header { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
.ip-row { display: flex; gap: 18px; align-items: center; padding: 22px 0; border-bottom: 1px solid #edf0eb; }
.ip-row:last-of-type { border: 0; }
.ip-version { color: var(--muted); font-size: 13px; flex-shrink: 0; width: 42px; }
.ip-address { flex: 1; min-width: 0; font: 20px ui-monospace, monospace; overflow-wrap: anywhere; }
.ip-muted { color: var(--muted); font-size: 13px; line-height: 1.7; }
.button { min-height: 44px; }
.ip-actions { display: flex; gap: 8px; }
form { display: flex; align-items: flex-end; gap: 12px; margin: 22px 0; }
.field { flex: 1; min-width: 0; }
.field input { font-family: ui-monospace, monospace; min-height: 44px; }
dl { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 24px; margin: 24px 0 0; padding-top: 24px; border-top: 1px solid #edf0eb; }
dt { color: var(--muted); font-size: 12px; margin-bottom: 8px; }
dd { margin: 0; font-size: 14px; overflow-wrap: anywhere; }
.ip-source { margin-top: 24px; }
@media (max-width: 680px) {
  .ip-card { padding: 20px; }
  .ip-row { flex-wrap: wrap; gap: 12px; }
  .ip-address { font-size: 17px; }
  .ip-actions { width: 100%; padding-left: 54px; }
}
</style>
