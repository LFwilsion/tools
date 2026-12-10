<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { Check, Clock3, Copy, Download, Fingerprint, Pencil, Plus, Search, SearchX, Trash2, Upload, X } from 'lucide-vue-next'
import ExportDialog from './ExportDialog.vue'
import AccountDialog from './AccountDialog.vue'
import { now } from './session.js'

const props = defineProps({ api: Function, valid: Function })
const rows = ref([]), query = ref(''), loading = ref(true), loadError = ref(''), clock = ref(now())
const dialog = ref(''), target = ref(null), copied = ref(''), notice = ref(''), addButton = ref(null)
let generation = 0, fetching = false, nextRead = 0, alive = true, timer, noticeTimer, copyTimer, returnFocus
const filtered = computed(() => {
  const term = query.value.trim().toLocaleLowerCase()
  return rows.value.filter(row => [row.issuer, row.account].some(s => (s || '').toLocaleLowerCase().includes(term)))
})
function announce(text) {
  clearTimeout(noticeTimer)
  notice.value = text
  noticeTimer = setTimeout(() => { notice.value = '' }, 3200)
}
async function refresh(force = false) {
  if (!props.valid() || document.hidden || (fetching && !force)) return
  const seq = ++generation, start = now()
  fetching = true
  try {
    const data = await props.api('/accounts')
    if (!alive || seq !== generation || document.hidden) return
    // Unix seconds are rounded down. Hide the code before the earliest possible rollover.
    rows.value = data.accounts.map(row => ({ ...row, deadline: start + (row.expiresAt - data.serverTime - 1) * 1000 }))
    clock.value = now()
    nextRead = clock.value + 800
    loadError.value = ''
  } catch (err) {
    if (alive && seq === generation) {
      loadError.value = err.message
      nextRead = now() + 3000
    }
  } finally {
    if (seq === generation) { fetching = false; loading.value = false }
  }
}
const seconds = row => Math.min(row.period, Math.max(0, Math.ceil((row.deadline - clock.value) / 1000)))
function codeText(code) {
  const middle = Math.ceil(code.length / 2)
  return `${code.slice(0, middle)} ${code.slice(middle)}`
}
function tick() {
  const time = now()
  const woke = time - clock.value > 2000
  clock.value = time
  if (document.hidden || !props.valid()) return
  if (woke) return invalidate()
  if (time >= nextRead && (loadError.value || rows.value.some(row => row.deadline <= time))) void refresh()
}
function invalidate() {
  generation++
  fetching = false
  clock.value = now()
  rows.value = rows.value.map(row => ({ ...row, code: '', deadline: 0 }))
  copied.value = ''
  if (!document.hidden) void refresh(true)
}
function openDialog(type, row = null) {
  if (!props.valid()) return
  returnFocus = row ? document.getElementById(`${type}-${row.id}`) : document.activeElement
  target.value = row ? { id: row.id, issuer: row.issuer, account: row.account, origins: row.origins, rules: row.rules } : null
  dialog.value = type
}
function closeDialog() {
  dialog.value = ''
  target.value = null
  nextTick(() => { (returnFocus?.isConnected ? returnFocus : addButton.value)?.focus() })
}
async function saved(text) {
  closeDialog()
  announce(text)
  await refresh(true)
}
async function copyCode(row) {
  if (!props.valid() || document.hidden) return
  if (row.deadline <= now() || !row.code) { tick(); return }
  try {
    if (navigator.clipboard?.writeText) await navigator.clipboard.writeText(row.code)
    else {
      const field = document.createElement('textarea')
      field.value = row.code
      field.style.position = 'fixed'
      field.style.opacity = '0'
      const active = document.activeElement
      document.body.append(field)
      try { field.select(); if (!document.execCommand('copy')) throw new Error() }
      finally { field.remove(); active?.focus() }
    }
    if (!alive || !props.valid()) return
    copied.value = row.id
    clearTimeout(copyTimer)
    copyTimer = setTimeout(() => { copied.value = '' }, 1600)
    announce('验证码已复制')
  } catch { announce('复制失败，请检查浏览器剪贴板权限。') }
}
onMounted(() => {
  void refresh()
  timer = setInterval(tick, 150)
  document.addEventListener('visibilitychange', invalidate)
  window.addEventListener('pageshow', invalidate)
  window.addEventListener('pagehide', invalidate)
})
onUnmounted(() => {
  alive = false
  generation++
  clearInterval(timer); clearTimeout(noticeTimer); clearTimeout(copyTimer)
  document.removeEventListener('visibilitychange', invalidate)
  window.removeEventListener('pageshow', invalidate)
  window.removeEventListener('pagehide', invalidate)
})
</script>

<template>
  <section class="workspace" aria-labelledby="page-title">
    <header class="page-head">
      <h1 id="page-title">谷歌验证码</h1>
      <div class="head-actions">
        <button class="button secondary" :disabled="!rows.length" @click="openDialog('export')"><Upload :size="16" />批量导出</button>
        <button class="button secondary" @click="openDialog('import')"><Download :size="16" />导入</button>
        <button ref="addButton" class="button primary" @click="openDialog('add')"><Plus :size="17" />添加账号</button>
      </div>
    </header>
    <div class="list-section">
      <div class="list-toolbar">
        <h2>验证码 <span class="count">{{ rows.length }}</span></h2>
        <div class="search-field"><Search :size="16" /><input v-model="query" type="search" aria-label="搜索账号" placeholder="搜索服务或账号" /><button v-if="query" class="icon-button" aria-label="清空搜索" @click="query = ''"><X :size="14" /></button></div>
      </div>
      <div v-if="loadError" class="read-error" role="alert"><span>{{ loadError }}</span><button class="text-button" @click="refresh(true)">重试</button></div>
      <div class="account-panel">
        <div v-if="loading && !rows.length" class="empty" role="status">正在加载账号…</div>
        <div v-else-if="!filtered.length" class="empty">
          <span class="empty-icon"><component :is="query.trim() ? SearchX : Fingerprint" :size="27" :stroke-width="1.5" /></span>
          <strong>{{ query.trim() ? '没有匹配的账号' : loadError ? '无法加载账号' : '暂无账号' }}</strong>
          <p v-if="query.trim()">试试其他服务或账号名称。</p><p v-else-if="!loadError">添加账号或导入谷歌验证器迁移二维码。</p>
        </div>
        <ul v-else class="accounts">
          <li v-for="row in filtered" :key="row.id" class="account-row">
            <div class="identity"><span class="avatar" aria-hidden="true">{{ Array.from(row.issuer || row.account || '·')[0].toLocaleUpperCase() }}</span>
              <div class="names"><strong>{{ row.issuer || row.account }}</strong><span v-if="row.issuer">{{ row.account }}</span></div>
            </div>
            <div class="token">
              <button type="button" class="digits" title="点击复制验证码" :disabled="!seconds(row)" @click="copyCode(row)">{{ seconds(row) > 0 ? codeText(row.code) : '••• •••' }}</button>
              <span class="countdown"><Clock3 :size="12" />{{ seconds(row) > 0 ? `${seconds(row)} 秒` : '更新中' }}</span>
            </div>
            <div class="row-actions">
              <button class="icon-button copy" :disabled="!seconds(row)" aria-label="复制验证码" title="复制验证码" @click="copyCode(row)"><component :is="copied === row.id ? Check : Copy" :size="16" /></button>
              <button :id="`export-${row.id}`" class="icon-button" aria-label="导出账号" title="导出账号" @click="openDialog('export', row)"><Upload :size="16" /></button>
              <button :id="`edit-${row.id}`" class="icon-button" aria-label="编辑账号" title="编辑账号" @click="openDialog('edit', row)"><Pencil :size="16" /></button>
              <button :id="`delete-${row.id}`" class="icon-button" aria-label="删除账号" title="删除账号" @click="openDialog('delete', row)"><Trash2 :size="16" /></button>
            </div>
          </li>
        </ul>
      </div>
    </div>
    <div v-if="notice" class="toast" role="status">{{ notice }}</div>
    <ExportDialog v-if="dialog === 'export'" :target="target" :rows="rows" :api="api" :valid="valid" @close="closeDialog" />
    <AccountDialog v-else-if="dialog" :kind="dialog" :target="target" :api="api" @close="closeDialog" @saved="saved" />
  </section>
</template>
