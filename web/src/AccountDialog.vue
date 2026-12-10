<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { Check, FileImage, FileUp, ImagePlus, KeyRound, ScanQrCode, X } from 'lucide-vue-next'
import { NSelect } from 'naive-ui'
import { maxRules, privateBackupURLs, quickOrigin, ruleModes, ruleURL } from './binding-rules.js'

const props = defineProps({ kind: String, target: Object, api: Function })
const emit = defineEmits(['close', 'saved'])
const mode = ref('manual'), issuer = ref(props.target?.issuer || ''), account = ref(props.target?.account || ''), secret = ref('')
const initialRules = props.target?.rules ?? (props.target?.origins || []).map(url => ({ url, mode: 'site' }))
let nextRule = 0
const draftRules = ref(initialRules.map(rule => ({ ...rule, key: nextRule++ })))
const ruleOptions = Object.entries(ruleModes).map(([value, label]) => ({ value, label }))
const openedRule = ref(null)
// A menu still in its leave animation must not accept input or appear in the accessibility tree.
const ruleMenuProps = (key, index) => ({
  id: `binding-menu-${key}`, role: 'listbox', 'aria-label': `匹配方式 ${index + 1}`,
  inert: openedRule.value !== key, 'aria-hidden': openedRule.value !== key,
})
const sites = ref(''), siteInput = ref(null), siteError = ref('')
const uri = ref(''), uris = ref([]), candidates = ref([]), selected = ref([]), previewed = ref(false)
const importMode = ref('qr'), backup = ref(''), backupPicker = ref(null)
const working = ref(false), committing = ref(false), error = ref(''), picker = ref(null)
const dialogEl = ref(null)
const importing = props.kind === 'import'
const title = { add: '添加账号', edit: '编辑账号', delete: '删除账号', import: '导入账号' }[props.kind]
const qrMode = computed(() => importing ? importMode.value === 'qr' : props.kind === 'add' && mode.value === 'qr')
const statuses = { new: '新账号', duplicate: '已存在', conflict: '存在冲突' }
const canSave = computed(() => {
  if (working.value || committing.value) return false
  if (importing) return previewed.value && selected.value.length > 0
  if (props.kind === 'delete') return true
  if (!account.value.trim()) return false
  return props.kind === 'edit' || (qrMode.value ? Boolean(uri.value) : Boolean(secret.value.trim()))
})
let alive = true
function addSites() {
  siteError.value = ''
  const added = new Set()
  const existing = new Set(draftRules.value.filter(rule => rule.mode === 'site').map(rule => quickOrigin(rule.url)))
  for (const [index, line] of sites.value.split('\n').entries()) {
    if (!line.trim()) continue
    const url = quickOrigin(line)
    if (!url || url.length > 2048) {
      siteError.value = `第 ${index + 1} 行请输入有效的 HTTPS 网址或本机 HTTP 网址。`
      return
    }
    if (!existing.has(url)) added.add(url)
  }
  if (!added.size) { siteError.value = '这些整站规则已存在。'; return }
  if (draftRules.value.length + added.size > maxRules) { siteError.value = `最多添加 ${maxRules} 条规则。`; return }
  for (const url of added) draftRules.value.push({ url, mode: 'site', key: nextRule++ })
  sites.value = ''
  siteInput.value?.focus()
}
function normalizeRow(rule) {
  const normalized = ruleURL(rule.url, rule.mode)
  if (normalized) rule.url = normalized
}
function editRuleURL(rule, event) {
  const input = event.target
  const url = input.value.replace(/\n/g, '')
  if (url !== input.value) {
    const caret = input.value.slice(0, input.selectionStart).replace(/\n/g, '').length
    input.value = url
    input.setSelectionRange(caret, caret)
  }
  rule.url = url
  siteError.value = ''
}
function submitRuleURL(event) {
  if (event.isComposing) return
  event.preventDefault()
  event.target.form.requestSubmit()
}
function updateRuleMenu(key, shown) {
  if (shown || openedRule.value === key) openedRule.value = shown ? key : null
}
function preventDialogEscape(event) {
  // Let NSelect process Escape, but suppress the native dialog's cancel action.
  if (openedRule.value !== null) event.preventDefault()
}
async function removeRule(index) {
  draftRules.value.splice(index, 1)
  siteError.value = ''
  await nextTick()
  const next = draftRules.value[Math.min(index, draftRules.value.length - 1)]
  if (next) document.getElementById(`binding-url-${next.key}`)?.focus()
  else siteInput.value?.focus()
}
function changeMode(value) {
  if (working.value || committing.value || mode.value === value) return
  mode.value = value
  error.value = ''; secret.value = ''; uri.value = ''; issuer.value = ''; account.value = ''
}
function close() { if (!committing.value) emit('close') }
function backdropClick(event) {
  if (event.target !== dialogEl.value) return
  const { left, right, top, bottom } = dialogEl.value.getBoundingClientRect()
  if (event.clientX < left || event.clientX > right || event.clientY < top || event.clientY > bottom) close()
}
function resetImport() {
  backup.value = ''; uris.value = []; candidates.value = []; selected.value = []; previewed.value = false; error.value = ''
}
function changeImportMode(value) {
  if (working.value || committing.value || value === importMode.value) return
  importMode.value = value
  resetImport()
}
const importSource = () => importMode.value === 'tools' ? { backup: backup.value } : { uris: uris.value }
async function preview() {
  previewed.value = false
  candidates.value = []; selected.value = []
  const data = await props.api('/import/preview', 'POST', importSource())
  if (!alive) return
  candidates.value = data.candidates
  selected.value = data.candidates.filter(row => row.status === 'new').map(row => row.index)
  previewed.value = true
}
async function readImages(files) {
  if (!files.length || working.value || committing.value || !qrMode.value) return
  error.value = ''
  if (!importing && files.length > 1) { error.value = '请一次选择一张账号二维码图片。'; return }
  working.value = true
  if (!importing) { uri.value = ''; account.value = ''; issuer.value = '' }
  try {
    const { decodeImage, accountLabel, isMigration } = await import('./qr.js')
    const decoded = []
    for (const file of files) {
      if (!alive) return
      const value = await decodeImage(file)
      if (!alive) return
      if (importing && !isMigration(value)) throw new Error('请选择谷歌验证器导出的迁移二维码。普通账号二维码请使用「添加账号」。')
      decoded.push(value)
    }
    if (importing) {
      uris.value = [...new Set([...uris.value, ...decoded])]
      await preview()
    } else {
      const label = accountLabel(decoded[0])
      uri.value = decoded[0]; issuer.value = label.issuer; account.value = label.account
    }
  } catch (err) { if (alive) error.value = err.message }
  finally { if (alive) working.value = false }
}
function pick(event) {
  const files = Array.from(event.target.files)
  event.target.value = ''
  void readImages(files)
}
async function pickBackup(event) {
  const file = event.target.files[0]
  event.target.value = ''
  if (!file || working.value || committing.value || importMode.value !== 'tools') return
  resetImport()
  if (file.size === 0 || file.size > 1024 * 1024) { error.value = '请选择不超过 1 MiB 的 Tools 备份文件。'; return }
  working.value = true
  try {
    const bytes = await file.arrayBuffer()
    if (!alive) return
    const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
    if (!privateBackupURLs(text)) { error.value = '备份中包含无效或带查询参数的网址规则。'; return }
    backup.value = text
    await preview()
  } catch (err) {
    if (alive) {
      backup.value = ''
      error.value = err?.status === 400 ? err.message : '无法读取 Tools 备份文件。'
    }
  } finally { if (alive) working.value = false }
}
function paste(event) {
  if (!qrMode.value || working.value || committing.value) return
  const files = Array.from(event.clipboardData?.files || []).filter(file => file.type.startsWith('image/'))
  if (files.length) { event.preventDefault(); void readImages(files) }
}
async function save() {
  if (!canSave.value) return
  const names = { issuer: issuer.value.trim(), account: account.value.trim() }
  if (!importing && props.kind !== 'delete') {
    siteError.value = ''
    if (sites.value.trim()) {
      siteError.value = '请先点击「添加」，或清空尚未添加的网址。'
      siteInput.value?.focus()
      return
    }
    const raw = draftRules.value.map(({ url, mode }) => ({ url, mode }))
    if (JSON.stringify(raw) !== JSON.stringify(initialRules.map(({ url, mode }) => ({ url, mode })))) {
      const rules = [], seen = new Set()
      for (const [index, rule] of raw.entries()) {
        const url = ruleURL(rule.url, rule.mode)
        if (!url) { siteError.value = `第 ${index + 1} 条规则的网址无效。`; return }
        const key = `${rule.mode}:${url}`
        if (!seen.has(key)) { rules.push({ url, mode: rule.mode }); seen.add(key) }
      }
      if (rules.length > maxRules) { siteError.value = `最多添加 ${maxRules} 条规则。`; return }
      names.rules = rules
    }
  }
  committing.value = true; error.value = ''
  try {
    let message
    if (props.kind === 'delete') {
      await props.api(`/accounts/${encodeURIComponent(props.target.id)}`, 'DELETE')
      message = '账号已删除'
    } else if (importing) {
      const selections = candidates.value.filter(row => selected.value.includes(row.index) && (row.status !== 'duplicate' || row.canMerge))
        .map(row => row.status === 'duplicate' ? { index: row.index, mergeRules: true } : { index: row.index, allowConflict: row.status === 'conflict' })
      const data = await props.api('/import', 'POST', { ...importSource(), selections })
      message = `已导入 ${data.imported} 个账号${data.merged ? `，已合并 ${data.merged} 个账号的网址规则` : ''}`
    } else if (props.kind === 'edit') {
      const replacement = secret.value.trim()
      await props.api(`/accounts/${encodeURIComponent(props.target.id)}`, 'PATCH', replacement ? { ...names, secret: replacement } : names)
      message = '账号已更新'
    } else {
      const body = qrMode.value ? { uri: uri.value, ...names } : { ...names, secret: secret.value.trim() }
      await props.api('/accounts', 'POST', body)
      message = '账号已添加'
    }
    if (alive) emit('saved', message)
  } catch (err) { if (alive) error.value = err.message }
  finally { if (alive) committing.value = false }
}
onMounted(() => {
  dialogEl.value.showModal()
  document.addEventListener('paste', paste)
})
onUnmounted(() => { alive = false; document.removeEventListener('paste', paste) })
</script>

<template>
    <dialog ref="dialogEl" class="dialog account-dialog" :class="{ 'account-editor': kind === 'add' || kind === 'edit' }" aria-labelledby="dialog-title" @cancel.self.prevent="close" @keydown.esc.capture="preventDialogEscape" @click="backdropClick">
      <header class="dialog-head"><h2 id="dialog-title">{{ title }}</h2><button class="icon-button" aria-label="关闭" :disabled="committing" @click="close"><X :size="19" /></button></header>
      <form @submit.prevent="save">
        <div class="dialog-body">
          <div v-if="kind === 'add'" class="mode-switch" role="group" aria-label="添加方式">
            <button type="button" :aria-pressed="mode === 'manual'" :disabled="working || committing" @click="changeMode('manual')"><KeyRound :size="15" />手动输入</button>
            <button type="button" :aria-pressed="mode === 'qr'" :disabled="working || committing" @click="changeMode('qr')"><ScanQrCode :size="15" />二维码</button>
          </div>
          <template v-if="kind === 'delete'">
            <p class="delete-question">删除 <strong>{{ target.issuer ? `${target.issuer} · ` : '' }}{{ target.account }}</strong> 后，将无法在这里获取该账号的验证码。</p>
          </template>
          <div v-if="importing" class="mode-switch" role="group" aria-label="导入方式">
            <button type="button" :aria-pressed="qrMode" :disabled="working || committing" @click="changeImportMode('qr')"><ScanQrCode :size="15" />迁移二维码</button>
            <button type="button" :aria-pressed="!qrMode" :disabled="working || committing" @click="changeImportMode('tools')"><FileUp :size="15" />Tools 备份文件</button>
          </div>
          <template v-if="importing && !qrMode">
            <p class="help">备份含账号密钥，请妥善保管。</p>
            <input ref="backupPicker" type="file" accept=".json,application/json" hidden @change="pickBackup" />
            <button type="button" class="file-picker" :disabled="working || committing" @click="backupPicker.click()">
              <FileUp :size="21" /><strong>{{ working ? '正在读取…' : previewed ? '更换备份文件' : '选择 Tools 备份文件' }}</strong>
            </button>
          </template>
          <template v-if="qrMode">
            <p v-if="importing" class="help">在谷歌验证器中选择「转移账号」和「导出账号」，然后选择或粘贴所有迁移二维码图片。</p>
            <input ref="picker" type="file" accept="image/*" :multiple="importing" hidden @change="pick" />
            <button type="button" class="file-picker" :disabled="working || committing" @click="picker.click()" @dragover.prevent @drop.prevent="readImages(Array.from($event.dataTransfer.files))">
              <span class="file-icon"><ImagePlus :size="22" :stroke-width="1.6" /></span>
              <strong>{{ working ? '正在识别…' : uris.length ? '继续添加图片' : uri ? '更换二维码图片' : '选择二维码图片' }}</strong>
              <span>{{ importing ? '支持多选、拖入或直接粘贴图片' : '也可拖入或直接粘贴图片' }}</span>
            </button>
            <div v-if="importing && uris.length" class="preview-summary"><span><FileImage :size="15" />已读取 {{ uris.length }} 张二维码</span><button type="button" class="text-button" :disabled="working || committing" @click="resetImport">重新选择</button></div>
            <div v-if="uri" class="decoded"><Check :size="15" />已识别账号二维码</div>
          </template>
          <template v-if="kind === 'edit' || (kind === 'add' && (!qrMode || uri))">
            <div class="field"><label for="issuer">服务名称</label><input id="issuer" v-model="issuer" autocomplete="off" placeholder="例如 Google" :disabled="committing" /></div>
            <div class="field"><label for="account">账号名称</label><input id="account" v-model="account" autocomplete="off" placeholder="邮箱或用户名" required :disabled="committing" /></div>
            <div v-if="!qrMode" class="field"><label for="secret">{{ kind === 'edit' ? '新密钥（可选）' : '密钥' }}</label><input id="secret" v-model="secret" type="password" autocomplete="new-password" spellcheck="false" :placeholder="kind === 'edit' ? '留空保留当前密钥' : '输入设置密钥'" :required="kind === 'add'" :disabled="committing" /></div>
            <div class="field">
              <label for="sites">填充网址（可选）</label>
              <div class="binding-add">
                <textarea id="sites" ref="siteInput" v-model="sites" rows="2" autocomplete="off" spellcheck="false" placeholder="每行一个网址" :disabled="committing" :aria-describedby="siteError ? 'site-error' : undefined" @input="siteError = ''"></textarea>
                <button type="button" class="button secondary" :disabled="!sites.trim() || committing" @click="addSites">添加</button>
              </div>
              <p v-if="siteError" id="site-error" class="error" role="alert">{{ siteError }}</p>
              <fieldset class="binding-rules">
                <legend>将绑定到</legend>
                <p v-if="!draftRules.length" class="help">暂无网址规则</p>
                <div v-for="(rule, index) in draftRules" :key="rule.key" class="binding-row">
                  <textarea :id="`binding-url-${rule.key}`" :value="rule.url" :aria-label="`规则网址 ${index + 1}`" rows="1" autocomplete="off" spellcheck="false" :disabled="committing" @input="editRuleURL(rule, $event)" @keydown.enter="submitRuleURL" @blur="normalizeRow(rule)"></textarea>
                  <div class="binding-actions">
                    <NSelect v-model:value="rule.mode" class="binding-mode" size="small" role="combobox"
                      :aria-label="`匹配方式 ${index + 1}`" :aria-expanded="openedRule === rule.key" :aria-disabled="committing"
                      :aria-controls="openedRule === rule.key ? `binding-menu-${rule.key}` : undefined"
                      :options="ruleOptions" :to="dialogEl" :disabled="committing" display-directive="show"
                      :menu-props="ruleMenuProps(rule.key, index)"
                      :node-props="option => ({ role: 'option', 'aria-selected': option.value === rule.mode })"
                      @update:value="siteError = ''" @update:show="updateRuleMenu(rule.key, $event)" />
                    <button type="button" class="icon-button" :aria-label="`删除规则 ${index + 1}`" :disabled="committing" @click="removeRule(index)"><X :size="17" /></button>
                  </div>
                </div>
              </fieldset>
            </div>
          </template>
          <div v-if="importing && previewed" class="preview">
            <div class="preview-heading"><strong>选择账号</strong><span>已选 {{ selected.length }} / {{ candidates.length }}</span></div>
            <p v-if="!candidates.length" class="help">没有可导入的账号。</p>
            <div v-for="row in candidates" :key="row.index" class="import-candidate">
              <label class="candidate" :class="{ duplicate: row.status === 'duplicate' }">
                <input v-if="!row.canMerge" v-model="selected" type="checkbox" :value="row.index" :disabled="committing || row.status === 'duplicate'" />
                <span class="names"><strong>{{ row.issuer || row.account }}</strong><span v-if="row.issuer">{{ row.account }}</span></span>
                <span :class="['status', row.status]">{{ statuses[row.status] }}</span>
              </label>
              <ul v-if="row.rules?.length" class="import-rules">
                <li v-for="rule in row.rules" :key="`${rule.mode}:${rule.url}`"><span>{{ ruleModes[rule.mode] }}</span><span>{{ rule.url }}</span></li>
              </ul>
              <label v-if="row.canMerge" class="merge-rules">
                <input v-model="selected" type="checkbox" :value="row.index" :disabled="committing" /> 合并网址规则
              </label>
            </div>
            <p v-if="candidates.some(c => c.status === 'conflict')" class="help conflict-note">勾选存在冲突的账号即表示允许导入。</p>
          </div>
          <p v-if="error" class="error" role="alert">{{ error }}</p>
        </div>
        <footer class="dialog-foot">
          <button type="button" class="button secondary" :disabled="committing" @click="close">取消</button>
          <button type="submit" :class="['button', kind === 'delete' ? 'danger' : 'primary']" :disabled="!canSave">{{ committing ? '处理中…' : importing ? '确认导入' : kind === 'delete' ? '确认删除' : '保存' }}</button>
        </footer>
      </form>
    </dialog>
</template>