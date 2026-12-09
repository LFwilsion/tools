<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { ArrowRight, KeyRound, LockKeyhole, Plus, Search, Trash2, X } from 'lucide-vue-next'
import { now } from './session.js'
import { createMnemonicKey, isMnemonicPin, migrateMnemonicKey, unlockMnemonicKey } from './mnemonic.js'
import MnemonicDialog from './MnemonicDialog.vue'
import MnemonicAdd from './MnemonicAdd.vue'
import MnemonicDetail from './MnemonicDetail.vue'

const props = defineProps({ api: Function, valid: Function })
const rows = shallowRef([]), config = shallowRef(null), key = shallowRef(null)
const query = ref(''), loading = ref(true), loadError = ref(''), notice = ref('')
const panel = ref(''), target = shallowRef(null), access = shallowRef(null)
const oldPassword = ref(''), pin = ref(''), confirmation = ref(''), authError = ref(''), pending = ref(false)
const selecting = ref(false), selected = ref([]), deleting = ref(false), deleteError = ref('')
const deleteIDs = shallowRef([]), singleDelete = ref(false)
const allFiltered = computed(() => filtered.value.length > 0 && filtered.value.every(row => selected.value.includes(row.id)))
const legacy = computed(() => !!config.value && config.value.mode !== 'pin')
const settingPin = computed(() => !config.value || legacy.value)
const authTitle = computed(() => legacy.value ? '将独立密码更换为 PIN 码' : settingPin.value ? '设置 PIN 码' : '解锁助记词')
const pinInput = ref(null)
const duration = 5 * 60 * 1000
const pinFormatError = 'PIN 码必须是 6 位数字（0–9）。'
let alive = true, generation = 0, listRequest = 0, deadline = 0, monotonicDeadline = 0, timer, destination
const filtered = computed(() => {
  const term = query.value.trim().toLocaleLowerCase()
  return rows.value.filter(row => [row.platform, row.account, String(row.count)].some(s => s.toLocaleLowerCase().includes(term)))
})
function clearCredentials() {
  oldPassword.value = ''; pin.value = ''; confirmation.value = ''
}
function close() {
  generation++
  panel.value = ''; target.value = null; access.value = null
  clearCredentials(); authError.value = ''; pending.value = false
}
function lock(message = '') {
  close(); selecting.value = false; selected.value = []; deleteIDs.value = []; deleteError.value = ''
  key.value = null; deadline = 0; monotonicDeadline = 0; notice.value = message
}
function check() {
  if (!alive) return false
  if (!props.valid()) {
    lock(); rows.value = []; config.value = null
    return false
  }
  if (deadline && (now() >= deadline || performance.now() >= monotonicDeadline)) lock('解锁已到期，请重新输入 PIN 码。')
  return !document.hidden
}
async function refresh() {
  if (!check()) return
  const seq = ++listRequest
  loading.value = true
  try {
    const data = await props.api('/mnemonics')
    if (!check() || seq !== listRequest) return
    rows.value = data.entries
    config.value = data.config
    loadError.value = ''
  } catch (err) {
    if (check() && seq === listRequest) loadError.value = err.message
  } finally {
    if (alive && seq === listRequest) loading.value = false
  }
}
function enter() {
  const seq = ++generation
  access.value = () => check() && generation === seq ? key.value : null
  if (destination === 'select') { selecting.value = true; panel.value = ''; return }
  panel.value = destination
}
function open(kind, row = null) {
  if (!check() || loading.value || loadError.value || deleting.value) return
  close(); notice.value = ''
  destination = kind; target.value = row
  if (key.value) enter()
  else panel.value = 'password'
}
function beginDelete(row = null) {
  if (!check() || deleting.value) return
  const ids = row ? [row.id] : selected.value.filter(id => filtered.value.some(item => item.id === id))
  if (!ids.length || ids.length > 128 || deleting.value) return
  deleteIDs.value = ids; singleDelete.value = !!row; deleteError.value = ''
  open('delete')
}
function selectFiltered(event) {
  if (!check() || !key.value || deleting.value) return
  selected.value = event.target.checked ? filtered.value.slice(0, 128).map(row => row.id) : []
}
watch(query, () => { selected.value = [] })
async function removeEntries() {
  if (!access.value?.() || deleting.value || panel.value !== 'delete') return
  const ids = [...deleteIDs.value], seq = generation
  deleting.value = true; deleteError.value = ''; listRequest++
  try {
    if (singleDelete.value) await props.api(`/mnemonics/${encodeURIComponent(ids[0])}`, 'DELETE')
    else await props.api('/mnemonics/delete', 'POST', { ids })
    rows.value = rows.value.filter(row => !ids.includes(row.id))
    if (check() && generation === seq) {
      close(); selecting.value = false; selected.value = []; deleteIDs.value = []; notice.value = '助记词已删除'
    }
  } catch (err) {
    if (check() && generation === seq) deleteError.value = err.message || '删除失败，请重试。'
  } finally {
    deleting.value = false
    if (alive) void refresh()
  }
}
function protectCopy(event) {
  if (panel.value === 'password' || !access.value?.()) event.preventDefault()
}
function checkPinPaste(event) {
  // Single-line password inputs silently strip line breaks from pasted text.
  if (/[\r\n]/.test(event.clipboardData?.getData('text/plain') || '')) {
    event.preventDefault()
    if (event.currentTarget.id === 'vault-confirmation') confirmation.value = ''
    else pin.value = ''
    authError.value = pinFormatError
  }
}
watch(pin, value => {
  if (!settingPin.value && isMnemonicPin(value)) void unlock()
})
async function unlock() {
  if (!check() || panel.value !== 'password' || pending.value || loading.value || loadError.value) return
  const previous = config.value, migrate = legacy.value, configure = settingPin.value
  if (migrate && !oldPassword.value) { authError.value = '请输入原独立密码。'; return }
  if (!isMnemonicPin(pin.value)) { authError.value = pinFormatError; return }
  if (configure && pin.value !== confirmation.value) { authError.value = '两次输入的 PIN 码不一致。'; return }
  const seq = ++generation, expires = now() + duration, monotonicExpires = performance.now() + duration
  const current = () => check() && generation === seq
  const usable = () => {
    if (!current()) return false
    if (now() < expires && performance.now() < monotonicExpires) return true
    lock('解锁已到期，请重新输入 PIN 码。')
    return false
  }
  pending.value = true; authError.value = ''
  let sentConfig = false
  try {
    let operation
    if (migrate) operation = migrateMnemonicKey(oldPassword.value, pin.value, previous)
    else if (configure) operation = createMnemonicKey(pin.value)
    else operation = unlockMnemonicKey(pin.value, previous)
    clearCredentials()
    const result = await operation
    if (!usable()) return
    if (configure) {
      sentConfig = true
      if (migrate) await props.api('/mnemonics/pin', 'POST', { previousSalt: previous.salt, config: result.config })
      else await props.api('/mnemonics/setup', 'POST', result.config)
      if (!usable()) return
      config.value = result.config
    }
    key.value = configure ? result.key : result
    deadline = expires; monotonicDeadline = monotonicExpires
    pending.value = false
    enter()
  } catch (err) {
    if (usable()) authError.value = sentConfig && err.status === 409 ? '助记词设置已更新，请输入当前 PIN 码。' : err.message
  } finally {
    if (generation === seq) {
      pending.value = false
      if (authError.value && !settingPin.value) {
        await nextTick()
        if (current()) pinInput.value?.focus()
      }
    }
    // The server may have committed a config change even if this dialog was dismissed.
    if (sentConfig && alive) void refresh()
  }
}
async function createEntry(payload) {
  try {
    await props.api('/mnemonics', 'POST', payload)
  } catch (err) {
    // A lost response can leave a committed record. The retry keeps its original UUID.
    if (!check() || (err.status && err.status !== 409 && err.status < 500)) throw err
    const data = await props.api('/mnemonics')
    if (!data.entries.some(row => row.id === payload.id && row.account === payload.account && row.platform === payload.platform && row.count === payload.count)) throw err
  } finally {
    if (alive) void refresh()
  }
}
function saved() {
  if (!access.value?.()) return
  close(); notice.value = '助记词已保存'
}
function visibility() {
  if (document.hidden) { close(); listRequest++ }
  else void refresh()
}
function pagehide() { lock(); listRequest++ }
onMounted(() => {
  void refresh()
  timer = setInterval(check, 500)
  document.addEventListener('visibilitychange', visibility)
  window.addEventListener('pageshow', refresh)
  window.addEventListener('pagehide', pagehide)
})
onBeforeUnmount(() => {
  alive = false; lock(); clearInterval(timer)
  document.removeEventListener('visibilitychange', visibility)
  window.removeEventListener('pageshow', refresh)
  window.removeEventListener('pagehide', pagehide)
})
</script>

<template>
  <section class="workspace" aria-labelledby="mnemonic-title">
    <header class="page-head">
      <h1 id="mnemonic-title">助记词</h1>
      <div class="head-actions">
        <button v-if="key" class="button secondary" @click="lock('助记词已锁定')"><LockKeyhole :size="16" />立即锁定</button>
        <button class="button primary" :disabled="loading || !!loadError" @click="open('add')"><Plus :size="17" />添加助记词</button>
      </div>
    </header>
    <div class="list-section">
      <div class="list-toolbar">
        <h2>记录 <span class="count">{{ rows.length }}</span></h2>
        <button v-if="!selecting && rows.length" class="text-button" :disabled="loading || !!loadError || deleting" @click="open('select')">批量删除</button>
        <div class="search-field"><Search :size="16" /><input v-model="query" type="search" aria-label="搜索助记词" placeholder="搜索平台、账号或词数" /><button v-if="query" class="icon-button" aria-label="清空搜索" @click="query = ''"><X :size="14" /></button></div>
      </div>
      <div v-if="selecting" class="selection-toolbar">
        <label><input type="checkbox" :checked="allFiltered" :disabled="deleting || !filtered.length || filtered.length > 128" @change="selectFiltered" />全选当前筛选结果</label>
        <span role="status">已选 {{ selected.length }} 条</span>
        <button class="text-button" :disabled="!selected.length || deleting" @click="beginDelete()">删除所选</button>
        <button class="text-button" :disabled="deleting" @click="selecting = false; selected = []">取消</button>
        <span v-if="filtered.length > 128" class="help">每次最多选择 128 条</span>
      </div>
      <div v-if="loadError" class="read-error" role="alert">{{ loadError }}<button class="text-button" @click="refresh">重试</button></div>
      <div class="account-panel">
        <div v-if="loading && !rows.length" class="empty" role="status">正在读取助记词列表…</div>
        <div v-else-if="!filtered.length" class="empty"><span class="empty-icon"><KeyRound :size="26" /></span><strong>{{ loadError ? '无法读取列表' : query.trim() ? '没有匹配的记录' : '暂无助记词' }}</strong></div>
        <ul v-else class="accounts">
          <li v-for="row in filtered" :key="row.id" class="account-row mnemonic-row">
            <div class="identity"><input v-if="selecting" v-model="selected" type="checkbox" :value="row.id" :aria-label="`选择助记词 ${row.platform} · ${row.account}`" :disabled="deleting || (selected.length >= 128 && !selected.includes(row.id))" /><span class="avatar" aria-hidden="true">{{ Array.from(row.platform)[0] }}</span><div class="names"><strong>{{ row.platform }}</strong><span>{{ row.account }}</span></div></div>
            <span class="word-count">{{ row.count }} 个词</span>
            <div class="row-actions"><button class="button secondary" :disabled="loading || !!loadError || deleting" @click="open('detail', row)">查看详情</button>
            <button v-if="!selecting" class="icon-button delete-button" :aria-label="`删除助记词 ${row.platform} · ${row.account}`" :disabled="loading || !!loadError || deleting" @click="beginDelete(row)"><Trash2 :size="16" /></button></div>
          </li>
        </ul>
      </div>
      <p v-if="notice" class="help list-notice" role="status">{{ notice }}</p>
    </div>
    <MnemonicDialog v-if="panel" :key="panel" :pin="panel === 'password'" :title="panel === 'password' ? authTitle : panel === 'add' ? '添加助记词' : panel === 'delete' ? `删除所选 ${deleteIDs.length} 条助记词？` : '助记词详情'" @close="close" @copy.capture="protectCopy">
      <form v-if="panel === 'password'" class="pin-form" autocomplete="off" novalidate @submit.prevent="unlock">
        <div v-if="legacy" class="field"><label for="vault-old-password">原独立密码</label><input id="vault-old-password" v-model="oldPassword" type="password" autocomplete="off" :disabled="pending" autofocus /></div>
        <div class="field">
          <label for="vault-pin">PIN 码</label>
          <div class="pin-entry">
            <input id="vault-pin" ref="pinInput" v-model="pin" type="password" inputmode="numeric" autocomplete="off" :disabled="pending" :autofocus="!legacy" @paste="checkPinPaste" />
            <button v-if="!settingPin" type="submit" class="pin-go" aria-label="解锁" title="解锁" :disabled="pending || loading || !!loadError"><ArrowRight :size="18" /></button>
          </div>
        </div>
        <div v-if="settingPin" class="field"><label for="vault-confirmation">确认 PIN 码</label><input id="vault-confirmation" v-model="confirmation" type="password" inputmode="numeric" autocomplete="off" :disabled="pending" @paste="checkPinPaste" /></div>
        <p v-if="authError" role="alert" class="error">{{ authError }}</p>
        <template v-if="settingPin">
          <p class="help">使用 6 位数字，遗忘后无法找回。</p>
          <button class="button primary" type="submit" :disabled="pending || loading || !!loadError">{{ pending ? '处理中…' : '设置并解锁' }}</button>
        </template>
      </form>
      <MnemonicAdd v-else-if="panel === 'add'" :create-entry="createEntry" :access="access" @close="close" @saved="saved" />
      <template v-else-if="panel === 'delete'">
        <div class="dialog-body"><p class="help">助记词及原图将永久删除，无法恢复。</p><p v-if="deleteError" class="error" role="alert">{{ deleteError }}</p></div>
        <footer class="dialog-foot"><button class="button secondary" :disabled="deleting" @click="close">取消</button><button class="button delete-confirm" :disabled="deleting" @click="removeEntries">{{ deleting ? '删除中…' : '删除' }}</button></footer>
      </template>
      <MnemonicDetail v-else :entry="target" :api="api" :access="access" />
    </MnemonicDialog>
  </section>
</template>

<style scoped>
.mnemonic-row { grid-template-columns: minmax(0,1fr) auto auto; }
.row-actions, .selection-toolbar { display: flex; align-items: center; gap: 12px; }
.selection-toolbar { flex-wrap: wrap; margin-bottom: 12px; font-size: 13px; }
.selection-toolbar label { display: flex; align-items: center; gap: 6px; }
.selection-toolbar input, .identity input { width: 16px; height: 16px; accent-color: var(--green); flex-shrink: 0; }
.delete-button { color: #a53b36; }
.delete-confirm { background: #a53b36; color: white; }
.list-toolbar { flex-wrap: wrap; gap: 12px; }
.word-count { font-size: 13px; color: var(--muted); }
.list-notice { margin-top: 12px; }
@media (max-width: 470px) {
  .mnemonic-row { grid-template-columns: minmax(0,1fr) auto; }
  .mnemonic-row .identity { grid-row: 1 / 3; }
  .word-count { text-align: right; }
}
.pin-form { display: grid; gap: 16px; padding: 22px 32px 32px; }
.pin-form .help { margin: -5px 0 0; }
.pin-form .error { margin: 0; }
.pin-form input[inputmode="numeric"] { letter-spacing: .35em; }
.pin-entry { display: flex; align-items: center; padding-right: 4px; border: 1px solid #cfd8cf; border-radius: 7px; }
.pin-entry:focus-within { border-color: var(--green); box-shadow: 0 1px var(--green); }
.pin-entry input { flex: 1; min-width: 0; border: 0; outline: none; }
.pin-go { display: grid; place-items: center; width: 33px; height: 33px; border: 0; border-radius: 6px; background: var(--green); color: #fff; }
</style>
