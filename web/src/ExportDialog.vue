<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { Archive, ChevronLeft, ChevronRight, Download, ShieldAlert, X } from 'lucide-vue-next'

const props = defineProps({ target: Object, rows: Array, api: Function, valid: Function })
const emit = defineEmits(['close'])
const dialog = ref(null), caption = ref(null), format = ref('standard'), selected = ref([])
const ids = computed(() => {
  if (props.target) return [Number(props.target.id)]
  const checked = new Set(selected.value)
  return props.rows.filter(row => checked.has(row.id)).map(row => Number(row.id))
})
const allSelected = computed(() => props.rows.length > 0 && ids.value.length === props.rows.length)
const pages = shallowRef([]), index = ref(0), previewUrl = ref(''), busy = ref(''), error = ref('')
let alive = true
const active = () => alive && props.valid()

function releasePreview() {
  if (previewUrl.value) URL.revokeObjectURL(previewUrl.value)
  previewUrl.value = ''
}
function configure() {
  releasePreview()
  pages.value = []
  error.value = ''
}
function close() { emit('close') }
onMounted(() => {
  dialog.value.showModal()
  window.addEventListener('pagehide', close)
})
onBeforeUnmount(() => {
  alive = false
  configure()
  window.removeEventListener('pagehide', close)
})

async function showPage(items, position) {
  const { qrPng } = await import('./export-images.js')
  if (!active()) return
  const png = await qrPng(items[position].uri)
  if (!active()) return
  releasePreview()
  previewUrl.value = URL.createObjectURL(png)
  index.value = position
  pages.value = items
}
async function generate() {
  if (!active() || busy.value || !ids.value.length) return
  busy.value = 'generate'
  error.value = ''
  try {
    const data = await props.api('/export', 'POST', { ids: ids.value, format: format.value })
    if (!active()) return
    if (format.value === 'tools') {
      if (data.backup?.format !== 'tools-totp-backup' || data.backup.version !== 1 || !Array.isArray(data.backup.accounts) || data.backup.accounts.length !== ids.value.length) throw new Error()
      const url = URL.createObjectURL(new Blob([JSON.stringify(data.backup)], { type: 'application/json' }))
      try { saveFile(url, 'tools-totp-backup-v1.json') }
      finally { setTimeout(() => URL.revokeObjectURL(url), 0) }
      return
    }
    if (!Array.isArray(data.pages) || !data.pages.length || !data.pages.every(page => typeof page?.uri === 'string' && page.uri && typeof page.label === 'string')) throw new Error()
    await showPage(data.pages, 0)
    await nextTick()
    caption.value?.focus()
  } catch (err) {
    if (active()) error.value = err?.status === 400 ? err.message : format.value === 'tools' ? '无法下载备份文件，请重试。' : '无法生成二维码，请检查所选账号和格式后重试。'
  } finally { busy.value = '' }
}
async function navigate(position) {
  if (!active() || busy.value || position < 0 || position >= pages.value.length) return
  busy.value = 'page'
  error.value = ''
  try { await showPage(pages.value, position) }
  catch { if (active()) error.value = '无法显示此页二维码，请重试。' }
  finally { busy.value = '' }
}
function saveFile(url, name) {
  const link = document.createElement('a')
  link.href = url
  link.download = name
  link.click()
}
async function download(bulk) {
  if (!active() || busy.value || !previewUrl.value) return
  busy.value = bulk ? 'zip' : 'png'
  error.value = ''
  try {
    const { pngFilename, zipPages } = await import('./export-images.js')
    if (!active()) return
    if (bulk) {
      const zip = await zipPages(pages.value, format.value, active)
      if (!zip || !active()) return
      const url = URL.createObjectURL(zip)
      try { saveFile(url, `authenticator-${format.value}.zip`) }
      finally { setTimeout(() => URL.revokeObjectURL(url), 0) }
    } else {
      saveFile(previewUrl.value, pngFilename(format.value, index.value, pages.value.length))
    }
  } catch { if (active()) error.value = '文件生成失败，请重试。' }
  finally { busy.value = '' }
}
</script>

<template>
  <dialog ref="dialog" class="dialog" aria-labelledby="export-title" aria-describedby="export-disclosure" @cancel.prevent="close">
    <header class="dialog-head">
      <h2 id="export-title">{{ target ? '导出账号' : '批量导出' }}</h2>
      <button class="icon-button" aria-label="关闭" @click="close"><X :size="19" /></button>
    </header>
    <div class="dialog-body">
      <div id="export-disclosure" class="export-disclosure"><ShieldAlert :size="18" /><p>二维码和下载文件含有账号密钥。任何人取得后都能生成这些账号的验证码。请仅在私密环境中查看，并妥善保管文件。</p></div>
      <template v-if="!pages.length">
        <p v-if="target" class="delete-question"><strong>{{ target.issuer }}</strong> {{ target.account }}</p>
        <fieldset v-else class="export-options" :disabled="!!busy">
          <legend>选择账号</legend>
          <label class="candidate export-select-all"><input type="checkbox" :checked="allSelected" :indeterminate="ids.length > 0 && !allSelected" @change="selected = $event.target.checked ? rows.map(row => row.id) : []" />全选账号 <span class="count">已选 {{ ids.length }}</span></label>
          <div class="export-accounts">
            <label v-for="row in rows" :key="row.id" class="candidate"><input v-model="selected" type="checkbox" :value="row.id" /><span class="names"><strong>{{ row.issuer || row.account }}</strong><span v-if="row.issuer">{{ row.account }}</span></span></label>
          </div>
        </fieldset>
        <fieldset class="export-options" :disabled="!!busy"><legend>导出格式</legend>
          <label class="export-format"><input v-model="format" type="radio" value="standard" name="format" /><span>标准账号二维码<small>每个账号一张，适用于支持 TOTP 的验证器。</small></span></label>
          <label class="export-format"><input v-model="format" type="radio" value="migration" name="format" /><span>Google 验证器迁移码<small>用于 Google 验证器的「转移账号」功能。</small></span></label>
          <label class="export-format"><input v-model="format" type="radio" value="tools" name="format" /><span>Tools 备份文件<small>包含账号、验证码参数和网址规则。</small></span></label>
        </fieldset>
      </template>
      <template v-else>
        <figure class="export-preview"><img :src="previewUrl" alt="账号导出二维码" /><figcaption ref="caption" tabindex="-1" aria-live="polite">{{ pages[index].label }}</figcaption></figure>
        <nav v-if="pages.length > 1" class="export-pager" aria-label="二维码分页">
          <button class="icon-button" aria-label="上一页" :disabled="!!busy || index === 0" @click="navigate(index - 1)"><ChevronLeft :size="18" /></button>
          <span aria-live="polite">第 {{ index + 1 }} 页 / 共 {{ pages.length }} 页</span>
          <button class="icon-button" aria-label="下一页" :disabled="!!busy || index + 1 === pages.length" @click="navigate(index + 1)"><ChevronRight :size="18" /></button>
        </nav>
      </template>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
    </div>
    <footer class="dialog-foot export-foot">
      <template v-if="!pages.length"><button class="button secondary" @click="close">取消</button><button class="button primary" :disabled="!!busy || !ids.length" @click="generate">{{ busy ? '正在生成…' : format === 'tools' ? '下载备份文件' : '生成二维码' }}</button></template>
      <template v-else>
        <button class="text-button" :disabled="!!busy" @click="configure">重新选择</button>
        <button class="button download-png" :class="target ? 'primary' : 'secondary'" :disabled="!!busy" @click="download(false)"><Download :size="15" />下载当前 PNG</button>
        <button v-if="!target" class="button primary" :disabled="!!busy" @click="download(true)"><Archive :size="15" />{{ busy === 'zip' ? '正在打包…' : '下载全部 PNG（ZIP）' }}</button>
      </template>
    </footer>
  </dialog>
</template>
