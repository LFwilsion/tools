<script setup>
import { computed, onBeforeUnmount, ref } from 'vue'
import { encryptWords, parseOcrWords, parsePastedWords } from './mnemonic.js'

const props = defineProps({ createEntry: Function, access: Function })
const emit = defineEmits(['close', 'saved'])
const platform = ref(''), account = ref(''), words = ref(Array(12).fill(''))
const image = ref(null), imageError = ref('')
const ocrStatus = ref('')
const reviewing = ref(false), saving = ref(false), error = ref(''), pasteError = ref('')
let id, alive = true, imageRequest = 0
let ocrController, wordsRevision = 0
const filled = computed(() => words.value.filter(Boolean).length)
function edit(event, index) {
  if (!props.access() || reviewing.value) { event.target.value = words.value[index]; return }
  words.value[index] = event.target.value
  wordsRevision++
  pasteError.value = ''; error.value = ''
}
function resize(event) {
  const count = event.target.valueAsNumber
  if (!props.access() || !Number.isInteger(count) || count < 1 || count > 128) {
    event.target.value = words.value.length
    return
  }
  words.value = Array.from({ length: count }, (_, i) => words.value[i] || '')
  wordsRevision++
  error.value = ''; pasteError.value = ''
}
function removeImage() {
  imageRequest++
  ocrController?.abort()
  image.value = null; imageError.value = ''; ocrStatus.value = ''
}
async function readImage(file, request) {
  const revision = wordsRevision, count = words.value.length
  const hadWords = words.value.some(Boolean)
  const current = () => alive && request === imageRequest && !reviewing.value && !!props.access()
  const controller = new AbortController()
  ocrController = controller
  const timer = setTimeout(() => controller.abort(), 25000)
  try {
    const buffer = await file.arrayBuffer()
    if (!current()) return
    image.value = { type: file.type, data: btoa(Array.from(new Uint8Array(buffer), byte => String.fromCharCode(byte)).join('')) }
    imageError.value = ''
    if (hadWords || wordsRevision !== revision) { ocrStatus.value = '已保留现有词位，未自动回填。'; return }
    ocrStatus.value = '正在本地识别英文助记词…'
    const { recognizeMnemonicImage } = await import('./mnemonicOcr.js')
    const text = await recognizeMnemonicImage(file, controller.signal)
    if (!current()) return
    if (wordsRevision !== revision) { ocrStatus.value = '已保留现有词位，未自动回填。'; return }
    words.value = parseOcrWords(text, count)
    wordsRevision++
    pasteError.value = ''; error.value = ''
    ocrStatus.value = '识别完成，请逐词核对。'
  } catch {
    if (current()) ocrStatus.value = '未能自动回填，请对照原图手工填写。'
  } finally {
    clearTimeout(timer)
    if (ocrController === controller) ocrController = undefined
  }
}
function paste(event, index) {
  if (!props.access() || reviewing.value) return
  const item = [...(event.clipboardData?.items || [])].find(entry => entry.type.startsWith('image/'))
  if (index === undefined && item) {
    const file = item.getAsFile()
    if (!file || file.size > 131072 || !['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) { imageError.value = '原图仅支持不超过 128 KiB 的 PNG、JPEG、WebP。'; return }
    ocrController?.abort()
    void readImage(file, ++imageRequest)
    return
  }
  const text = event.clipboardData?.getData('text/plain') || ''
  try {
    if (index === undefined) words.value = parsePastedWords(text)
    else {
      // Allow a single numbered word when its printed number matches the selected slot.
      const trimmed = text.trim(), marker = /^(\d+)(?=[.)、）:：．\s])/u.exec(trimmed)
      if (marker && Number(marker[1]) !== index + 1) throw new Error(`编号与词位不符，请粘贴到第 ${Number(marker[1])} 个词的位置。`)
      const parsed = parsePastedWords(marker ? '1' + trimmed.slice(marker[1].length) : trimmed)
      if (parsed.length !== 1) throw new Error('每个词位只能粘贴一个词。多个词请使用「整组粘贴」。')
      words.value[index] = parsed[0]
    }
    wordsRevision++
    pasteError.value = ''; error.value = ''
  } catch (err) { pasteError.value = err.message }
}
function review() {
  if (!props.access() || pasteError.value) return
  if (!platform.value.trim() || !account.value.trim()) { error.value = '请填写平台和账号。'; return }
  const missing = words.value.indexOf('')
  if (missing !== -1) { error.value = `第 ${missing + 1} 个词尚未填写，请补全词位或调整词数。`; return }
  try { words.value.forEach(word => { if (parsePastedWords(word).length !== 1 || /\s/u.test(word)) throw new Error('每个词位只能填写一个词，请勿包含空白。') }) } catch (err) { error.value = err.message; return }
  platform.value = platform.value.trim(); account.value = account.value.trim()
  id = crypto.randomUUID()
  ocrController?.abort(); ocrStatus.value = ''
  error.value = ''; reviewing.value = true
}
async function save() {
  const key = props.access()
  if (!key || !reviewing.value || saving.value) return
  const entry = { id, platform: platform.value, account: account.value, count: words.value.length }
  const current = () => alive && !!props.access()
  saving.value = true; error.value = ''
  try {
    const sealed = await encryptWords(key, entry, words.value, image.value)
    if (!current()) return
    await props.createEntry({ ...entry, ...sealed })
    if (current()) emit('saved')
  } catch (err) {
    if (current()) error.value = err.message
  } finally { if (current()) saving.value = false }
}
onBeforeUnmount(() => { alive = false; ocrController?.abort(); words.value.fill(''); words.value = []; image.value = null; platform.value = ''; account.value = '' })
</script>

<template>
  <form autocomplete="off" @submit.prevent="reviewing ? save() : review()">
    <div class="dialog-body">
      <template v-if="!reviewing">
        <div class="field"><label for="mnemonic-platform">平台</label><input id="mnemonic-platform" v-model="platform" required autofocus /></div>
        <div class="field"><label for="mnemonic-account">账号</label><input id="mnemonic-account" v-model="account" required /></div>
        <div class="field">
          <label for="mnemonic-bulk">整组粘贴</label>
          <textarea id="mnemonic-bulk" rows="2" autocapitalize="off" spellcheck="false" aria-describedby="mnemonic-paste-help" placeholder="在这里粘贴整组助记词" @paste.prevent="paste($event)" @beforeinput.prevent @drop.prevent @input="$event.target.value = ''"></textarea>
          <p id="mnemonic-paste-help" class="help">可整组粘贴文本，也可先设词数再粘贴清晰的英文助记词图片。图片在浏览器内识别；识别结果需要逐词核对，原图随记录加密保存。</p>
          <img v-if="image" class="source-image" :src="`data:${image.type};base64,${image.data}`" alt="待核对的原始助记词图片" />
          <button v-if="image" type="button" class="button secondary" @click="removeImage">移除原图</button>
          <p v-if="ocrStatus" class="help" role="status">{{ ocrStatus }}</p>
          <p v-if="imageError" class="error" role="alert">{{ imageError }}</p>
        </div>
        <div class="field slot-count"><label for="mnemonic-count">词数</label><input id="mnemonic-count" type="number" min="1" max="128" :value="words.length" @change="resize" /><span>已填写 {{ filled }} / {{ words.length }}</span></div>
        <ol class="word-slots" aria-label="按序填写">
          <li v-for="(word, i) in words" :key="i"><label><span aria-hidden="true">{{ i + 1 }}</span><input :aria-label="`第 ${i + 1} 个词`" :value="word" placeholder="输入或粘贴" autocomplete="off" autocapitalize="off" spellcheck="false" @paste.prevent="paste($event, i)" @drop.prevent @input="edit($event, i)" /></label></li>
        </ol>
      </template>
      <template v-else>
        <div class="preview-heading"><strong>核对助记词顺序</strong><span>{{ words.length }} 个词</span></div>
        <p class="help">{{ platform }} · {{ account }}</p>
        <img v-if="image" class="source-image" :src="`data:${image.type};base64,${image.data}`" alt="用于核对顺序的原始图片" />
        <ol class="word-slots" aria-label="待确认的助记词"><li v-for="(word, i) in words" :key="i"><span>{{ i + 1 }}</span><strong>{{ word }}</strong></li></ol>
      </template>
      <p v-if="pasteError || error" class="error" role="alert">{{ pasteError || error }}</p>
    </div>
    <footer class="dialog-foot">
      <button v-if="reviewing" class="button secondary" type="button" :disabled="saving" @click="reviewing = false; error = ''">返回修改</button>
      <button v-else class="button secondary" type="button" @click="$emit('close')">取消</button>
      <button class="button primary" type="submit" :disabled="saving || !!pasteError">{{ reviewing ? saving ? '保存中…' : '确认保存' : '核对顺序' }}</button>
    </footer>
  </form>
</template>

<style scoped>
.slot-count { display: flex; align-items: center; gap: 10px; }
.slot-count label { margin: 0; }
.slot-count input { width: 75px; }
.slot-count > span, .word-slots span { font-size: 12px; color: var(--muted); }
.word-slots { margin: 0; padding: 0; list-style: none; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 7px; }
.word-slots li, .word-slots label { display: flex; align-items: baseline; min-width: 0; gap: 8px; }
.word-slots li { border: 1px solid var(--line); border-radius: 7px; padding: 8px; }
.word-slots li:focus-within { outline: 2px solid #6a9c7f; }
.word-slots label { width: 100%; }
.word-slots input { padding: 2px 0; width: 100%; min-width: 0; border: 0; outline: 0; background: transparent; }
.word-slots strong { font-size: 14px; overflow-wrap: anywhere; }
.source-image { display: block; max-width: 100%; max-height: 260px; object-fit: contain; border: 1px solid var(--line); border-radius: 7px; }
</style>
