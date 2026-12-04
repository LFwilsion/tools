<script setup>
import { computed, onBeforeUnmount, ref } from 'vue'
import { encryptWords, parsePastedWords } from './mnemonic.js'

const props = defineProps({ createEntry: Function, access: Function })
const emit = defineEmits(['close', 'saved'])
const platform = ref(''), account = ref(''), words = ref(Array(12).fill(''))
const reviewing = ref(false), saving = ref(false), error = ref(''), pasteError = ref('')
let id, alive = true
const filled = computed(() => words.value.filter(Boolean).length)
function resize(event) {
  const count = event.target.valueAsNumber
  if (!props.access() || !Number.isInteger(count) || count < 1 || count > 128) {
    event.target.value = words.value.length
    return
  }
  words.value = Array.from({ length: count }, (_, i) => words.value[i] || '')
  error.value = ''; pasteError.value = ''
}
function paste(event, index) {
  if (!props.access() || reviewing.value) return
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
    pasteError.value = ''; error.value = ''
  } catch (err) { pasteError.value = err.message }
}
function review() {
  if (!props.access() || pasteError.value) return
  if (!platform.value.trim() || !account.value.trim()) { error.value = '请填写平台和账号。'; return }
  const missing = words.value.indexOf('')
  if (missing !== -1) { error.value = `第 ${missing + 1} 个词尚未粘贴，请补全词位或调整词数。`; return }
  platform.value = platform.value.trim(); account.value = account.value.trim()
  id = crypto.randomUUID()
  error.value = ''; reviewing.value = true
}
async function save() {
  const key = props.access()
  if (!key || !reviewing.value || saving.value) return
  const entry = { id, platform: platform.value, account: account.value, count: words.value.length }
  const current = () => alive && !!props.access()
  saving.value = true; error.value = ''
  try {
    const sealed = await encryptWords(key, entry, words.value)
    if (!current()) return
    await props.createEntry({ ...entry, ...sealed })
    if (current()) emit('saved')
  } catch (err) {
    if (current()) error.value = err.message
  } finally { if (current()) saving.value = false }
}
onBeforeUnmount(() => { alive = false; words.value.fill(''); words.value = []; platform.value = ''; account.value = '' })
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
          <p id="mnemonic-paste-help" class="help">用空格或换行分隔。带编号时请保留每个编号。也可设置词数，再逐个粘贴或替换对应位置的词。</p>
        </div>
        <div class="field slot-count"><label for="mnemonic-count">词数</label><input id="mnemonic-count" type="number" min="1" max="128" :value="words.length" @change="resize" /><span>已粘贴 {{ filled }} / {{ words.length }}</span></div>
        <ol class="word-slots" aria-label="按序粘贴">
          <li v-for="(word, i) in words" :key="i"><label><span aria-hidden="true">{{ i + 1 }}</span><input :aria-label="`第 ${i + 1} 个词`" :value="word" placeholder="粘贴" autocomplete="off" autocapitalize="off" spellcheck="false" @paste.prevent="paste($event, i)" @beforeinput.prevent @drop.prevent @input="$event.target.value = word" /></label></li>
        </ol>
      </template>
      <template v-else>
        <div class="preview-heading"><strong>核对助记词顺序</strong><span>{{ words.length }} 个词</span></div>
        <p class="help">{{ platform }} · {{ account }}</p>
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
.word-slots { margin: 0; padding: 0; list-style: none; display: grid; grid-template-columns: repeat(auto-fit, minmax(min(115px, 100%), 1fr)); gap: 7px; }
.word-slots li, .word-slots label { display: flex; align-items: baseline; min-width: 0; gap: 8px; }
.word-slots li { border: 1px solid var(--line); border-radius: 7px; padding: 8px; }
.word-slots li:focus-within { outline: 2px solid #6a9c7f; }
.word-slots label { width: 100%; }
.word-slots input { padding: 2px 0; width: 100%; min-width: 0; border: 0; outline: 0; background: transparent; }
.word-slots strong { font-size: 14px; overflow-wrap: anywhere; }
</style>
