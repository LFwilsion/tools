<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Check, FileImage, ImagePlus, KeyRound, ScanQrCode, X } from 'lucide-vue-next'

const props = defineProps({ kind: String, target: Object, api: Function })
const emit = defineEmits(['close', 'saved'])
const mode = ref('manual'), issuer = ref(props.target?.issuer || ''), account = ref(props.target?.account || ''), secret = ref('')
const initialSites = (props.target?.origins || []).join('\n')
const sites = ref(initialSites)
const binding = computed(() => {
  const origins = new Set()
  for (const [index, line] of sites.value.split('\n').entries()) {
    const text = line.trim()
    if (!text) continue
    const origin = loginOrigin(text)
    if (!origin) return { error: `第 ${index + 1} 行请输入完整的 HTTPS 网址，或本机回环地址的 HTTP 网址。域名不能有通配符，网址不能含用户信息。` }
    origins.add(origin)
  }
  return { origins: [...origins] }
})
const uri = ref(''), uris = ref([]), candidates = ref([]), selected = ref([]), previewed = ref(false)
const working = ref(false), committing = ref(false), error = ref(''), picker = ref(null)
const dialogEl = ref(null)
const importing = props.kind === 'import'
const title = { add: '添加账号', edit: '编辑账号', delete: '删除账号', import: '导入迁移二维码' }[props.kind]
const qrMode = computed(() => importing || (props.kind === 'add' && mode.value === 'qr'))
const statuses = { new: '新账号', duplicate: '已存在', conflict: '存在冲突' }
const canSave = computed(() => {
  if (working.value || committing.value) return false
  if (importing) return previewed.value && selected.value.length > 0
  if (props.kind === 'delete') return true
  if (!account.value.trim() || binding.value.error) return false
  return props.kind === 'edit' || (qrMode.value ? Boolean(uri.value) : Boolean(secret.value.trim()))
})
let alive = true
function loginOrigin(text) {
  const authority = /^https?:\/\/([^/?#]+)/i.exec(text)?.[1]
  if (!authority || authority.includes('@') || /[\\\t\r]/.test(text)) return null
  try {
    const url = new URL(text)
    const host = url.hostname
    if (url.username || url.password || /\*|%2a/i.test(host)) return null
    const loopback = host === 'localhost' || host === '[::1]' || /^127(?:\.\d{1,3}){3}$/.test(host)
    return url.protocol === 'https:' || loopback ? url.origin : null
  } catch { return null }
}
function changeMode(value) {
  if (working.value || committing.value || mode.value === value) return
  mode.value = value
  sites.value = ''
  error.value = ''; secret.value = ''; uri.value = ''; issuer.value = ''; account.value = ''
}
function close() { if (!committing.value) emit('close') }
function backdropClick(event) {
  if (event.target !== dialogEl.value) return
  const { left, right, top, bottom } = dialogEl.value.getBoundingClientRect()
  if (event.clientX < left || event.clientX > right || event.clientY < top || event.clientY > bottom) close()
}
function resetImport() {
  uris.value = []; candidates.value = []; selected.value = []; previewed.value = false; error.value = ''
}
async function preview() {
  previewed.value = false
  candidates.value = []; selected.value = []
  const data = await props.api('/import/preview', 'POST', { uris: uris.value })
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
  if (!importing) { uri.value = ''; account.value = ''; issuer.value = ''; sites.value = '' }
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
function paste(event) {
  if (!qrMode.value || working.value || committing.value) return
  const files = Array.from(event.clipboardData?.files || []).filter(file => file.type.startsWith('image/'))
  if (files.length) { event.preventDefault(); void readImages(files) }
}
async function save() {
  if (!canSave.value) return
  committing.value = true; error.value = ''
  try {
    let message
    const names = { issuer: issuer.value.trim(), account: account.value.trim() }
    if (sites.value !== initialSites) names.origins = binding.value.origins
    if (props.kind === 'delete') {
      await props.api(`/accounts/${encodeURIComponent(props.target.id)}`, 'DELETE')
      message = '账号已删除'
    } else if (importing) {
      const selections = candidates.value.filter(row => row.status !== 'duplicate' && selected.value.includes(row.index))
        .map(row => ({ index: row.index, allowConflict: row.status === 'conflict' }))
      const data = await props.api('/import', 'POST', { uris: uris.value, selections })
      message = `已导入 ${data.imported} 个账号`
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
    <dialog ref="dialogEl" class="dialog" aria-labelledby="dialog-title" @cancel.prevent="close" @click="backdropClick">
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
              <textarea id="sites" v-model="sites" rows="2" autocomplete="off" spellcheck="false" placeholder="https://example.com/login" :disabled="committing" :aria-invalid="Boolean(binding.error)" aria-describedby="site-help site-feedback"></textarea>
              <p id="site-help" class="help">每行一个目标域名</p>
              <div id="site-feedback" class="help" aria-live="polite">
                <p v-if="binding.error" class="error" role="alert">{{ binding.error }}</p>
                <template v-else-if="binding.origins.length">
                  <span>将绑定到</span>
                  <ul class="site-preview"><li v-for="origin in binding.origins" :key="origin">{{ origin }}</li></ul>
                </template>
              </div>
            </div>
          </template>
          <div v-if="importing && previewed" class="preview">
            <div class="preview-heading"><strong>选择账号</strong><span>已选 {{ selected.length }} / {{ candidates.length }}</span></div>
            <p v-if="!candidates.length" class="help">二维码中没有可导入的账号。</p>
            <label v-for="row in candidates" :key="row.index" class="candidate" :class="{ duplicate: row.status === 'duplicate' }">
              <input v-model="selected" type="checkbox" :value="row.index" :disabled="committing || row.status === 'duplicate'" />
              <span class="names"><strong>{{ row.issuer || row.account }}</strong><span v-if="row.issuer">{{ row.account }}</span></span>
              <span :class="['status', row.status]">{{ statuses[row.status] }}</span>
            </label>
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
