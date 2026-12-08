<script setup>
import { onBeforeUnmount, ref, shallowRef } from 'vue'
import { Copy, Download, Eye, EyeOff } from 'lucide-vue-next'
import { decryptMnemonic, mnemonicPng } from './mnemonic.js'

const props = defineProps({ entry: Object, api: Function, access: Function })
const shown = shallowRef(null), sourceImage = shallowRef(null), busy = ref(false)
const message = ref(''), error = ref('')
let alive = true
const current = () => alive && !!props.access()
function hide() {
  if (shown.value) shown.value.fill('')
  shown.value = null
  sourceImage.value = null
}
async function readMnemonic() {
  const sealed = await props.api(`/mnemonics/${encodeURIComponent(props.entry.id)}`)
  const key = alive && props.access()
  if (!key) return null
  return decryptMnemonic(key, props.entry, sealed)
}
async function readWords() {
  return shown.value || (await readMnemonic())?.words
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
    const record = await readMnemonic()
    if (current() && record) {
      shown.value = record.words
      sourceImage.value = record.image
    }
  } catch (err) { if (current()) error.value = err.message }
  finally { if (current()) busy.value = false }
}
async function download() {
  if (!current() || busy.value) return
  busy.value = true; error.value = ''; message.value = ''
  try {
    const record = await readMnemonic()
    if (!current() || !record) return
    const { words, image } = record
    const extensions = { 'image/png': 'png', 'image/jpeg': 'jpg', 'image/webp': 'webp' }
    const blob = image ? new Blob([Uint8Array.from(atob(image.data), char => char.charCodeAt(0))], { type: image.type }) : await mnemonicPng(words)
    if (!current()) return
    const clean = value => value.replace(/[<>:"/\\|?*\u0000-\u001f]/g, '_').replace(/[. ]+$/g, '').trim() || 'mnemonic'
    const filename = `${clean(props.entry.platform)}·${clean(props.entry.account)}.${image ? extensions[image.type] : 'png'}`
    const link = document.createElement('a'), url = URL.createObjectURL(blob)
    link.href = url; link.download = filename
    try { link.click() } finally { setTimeout(() => URL.revokeObjectURL(url), 0) }
    if (current()) message.value = '已导出图片'
  } catch (err) { if (current()) error.value = err.message }
  finally { if (current()) busy.value = false }
}
onBeforeUnmount(() => { alive = false; hide() })
</script>

<template>
  <div class="dialog-body">
    <div class="preview-heading"><strong>{{ entry.platform }} · {{ entry.account }}</strong><span>{{ entry.count }} 个词</span></div>
    <div>
      <p class="help">点击词位可复制单词。「复制整组」会按顺序用空格连接所有词。</p>
      <p class="help">有原图时按原样导出，不包含之后对词位的修改；没有原图时导出当前词位。图片和文件名含敏感信息，请妥善保管。</p>
      <img v-if="sourceImage" class="source-image" :src="`data:${sourceImage.type};base64,${sourceImage.data}`" alt="原始助记词图片" />
      <ol class="word-grid" aria-label="助记词顺序"><li v-for="i in entry.count" :key="i"><button type="button" :aria-label="`复制第 ${i} 个词`" :aria-describedby="shown ? `revealed-word-${i}` : undefined" :disabled="busy" @click="copy(i - 1)"><span>{{ i }}</span><strong :id="`revealed-word-${i}`">{{ shown ? shown[i - 1] : '••••' }}</strong></button></li></ol>
    </div>
    <p v-if="message" class="help" role="status">{{ message }}</p><p v-if="error" class="error" role="alert">{{ error }}</p>
  </div>
  <footer class="dialog-foot">
      <button class="button secondary" :disabled="busy" @click="reveal"><component :is="shown ? EyeOff : Eye" :size="15" />{{ shown ? '隐藏助记词' : '显示助记词' }}</button>
      <button class="button secondary" :disabled="busy" @click="copy()"><Copy :size="15" />复制整组</button>
      <button class="button secondary" :disabled="busy" @click="download"><Download :size="15" />导出图片</button>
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
.source-image { display: block; max-width: 100%; max-height: 260px; object-fit: contain; }
</style>
