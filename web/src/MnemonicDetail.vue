<script setup>
import { onBeforeUnmount, ref, shallowRef } from 'vue'
import { Copy, Download, Eye, EyeOff } from 'lucide-vue-next'
import { decryptWords, mnemonicPng } from './mnemonic.js'

const props = defineProps({ entry: Object, api: Function, access: Function })
const shown = shallowRef(null), confirming = ref(false), busy = ref(false)
const withPlatform = ref(false), withAccount = ref(false), message = ref(''), error = ref('')
let alive = true
const current = () => alive && !!props.access()
function hide() {
  if (shown.value) shown.value.fill('')
  shown.value = null
}
async function readWords() {
  if (shown.value) return shown.value
  const sealed = await props.api(`/mnemonics/${encodeURIComponent(props.entry.id)}`)
  const key = alive && props.access()
  if (!key) return null
  return decryptWords(key, props.entry, sealed)
}
function exportOptions() {
  if (!current() || busy.value) return
  hide(); message.value = ''; error.value = ''
  withPlatform.value = false; withAccount.value = false; confirming.value = true
}
async function copy(index) {
  if (!current() || busy.value) return
  busy.value = true; message.value = ''; error.value = ''
  const text = async () => {
    const words = await readWords()
    if (!current() || !words) throw new Error()
    return index === undefined ? words.join(' ') : words[index]
  }
  try {
    // Safari requires initiating the clipboard write during the click, before the network read.
    if (globalThis.ClipboardItem && navigator.clipboard?.write) {
      const data = text().then(value => {
        if (!current()) throw new Error()
        return new Blob([value], { type: 'text/plain' })
      })
      data.catch(() => {}) // A denied write may never consume the item's promise.
      await navigator.clipboard.write([new ClipboardItem({ 'text/plain': data })])
    } else {
      const value = await text()
      if (!current()) return
      await navigator.clipboard.writeText(value)
    }
    if (current()) message.value = index === undefined ? '整组助记词已复制' : `已复制第 ${index + 1} 个词`
  } catch { if (current()) error.value = '复制失败，请检查记录及浏览器剪贴板权限。' }
  finally { if (current()) busy.value = false }
}
async function reveal() {
  if (!current() || busy.value) return
  message.value = ''; error.value = ''
  if (shown.value) { hide(); return }
  busy.value = true
  try {
    const words = await readWords()
    if (current()) shown.value = words
  } catch (err) { if (current()) error.value = err.message }
  finally { if (current()) busy.value = false }
}
async function download() {
  if (!current() || !confirming.value || busy.value) return
  const platform = withPlatform.value ? props.entry.platform : '', account = withAccount.value ? props.entry.account : ''
  confirming.value = false; busy.value = true; error.value = ''; message.value = ''
  try {
    const words = await readWords()
    if (!current() || !words) return
    const blob = await mnemonicPng(words, platform, account)
    if (!current()) return
    const link = document.createElement('a'), url = URL.createObjectURL(blob)
    link.href = url; link.download = 'mnemonic.png'
    try { link.click() } finally { setTimeout(() => URL.revokeObjectURL(url), 0) }
    if (current()) message.value = '已生成 PNG'
  } catch (err) { if (current()) error.value = err.message }
  finally { if (current()) busy.value = false }
}
onBeforeUnmount(() => { alive = false; hide() })
</script>

<template>
  <div class="dialog-body">
    <div class="preview-heading"><strong>{{ entry.platform }} · {{ entry.account }}</strong><span>{{ entry.count }} 个词</span></div>
    <template v-if="confirming">
      <p class="export-disclosure">PNG 会完整显示助记词。任何获得图片的人都能读取这组词，请确认保存位置安全。</p>
      <fieldset class="export-options"><legend>图片信息（可选）</legend>
        <label class="export-format"><input v-model="withPlatform" type="checkbox" />包含平台</label>
        <label class="export-format"><input v-model="withAccount" type="checkbox" />包含账号</label>
      </fieldset>
    </template>
    <template v-else>
      <p class="help">点击词位可复制单词。「复制整组」会按顺序用空格连接所有词。</p>
      <ol class="word-grid" aria-label="助记词顺序"><li v-for="i in entry.count" :key="i"><button type="button" :aria-label="`复制第 ${i} 个词`" :aria-describedby="shown ? `revealed-word-${i}` : undefined" :disabled="busy" @click="copy(i - 1)"><span>{{ i }}</span><strong :id="`revealed-word-${i}`">{{ shown ? shown[i - 1] : '••••' }}</strong></button></li></ol>
    </template>
    <p v-if="message" class="help" role="status">{{ message }}</p><p v-if="error" class="error" role="alert">{{ error }}</p>
  </div>
  <footer class="dialog-foot">
    <template v-if="confirming"><button class="button secondary" @click="confirming = false">取消</button><button class="button primary" @click="download">确认导出</button></template>
    <template v-else>
      <button class="button secondary" :disabled="busy" @click="reveal"><component :is="shown ? EyeOff : Eye" :size="15" />{{ shown ? '隐藏助记词' : '显示助记词' }}</button>
      <button class="button secondary" :disabled="busy" @click="copy()"><Copy :size="15" />复制整组</button>
      <button class="button secondary" :disabled="busy" @click="exportOptions"><Download :size="15" />导出 PNG</button>
    </template>
  </footer>
</template>

<style scoped>
.preview-heading { align-items: baseline; margin: 0; }
.preview-heading strong { overflow-wrap: anywhere; }
.preview-heading span { white-space: nowrap; }
.word-grid { padding: 0; margin: 0; list-style: none; display: grid; grid-template-columns: repeat(auto-fit, minmax(min(115px, 100%), 1fr)); gap: 7px; }
.word-grid button { width: 100%; height: 100%; display: flex; align-items: baseline; gap: 8px; border: 1px solid var(--line); border-radius: 7px; background: #f8faf7; padding: 10px; text-align: start; }
.word-grid button:hover { background: var(--pale); }
.word-grid span { font-size: 12px; color: var(--muted); }
.word-grid strong { font-size: 14px; overflow-wrap: anywhere; }
.dialog-foot { flex-wrap: wrap; }
</style>
