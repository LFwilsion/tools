<script setup>
import { computed, ref } from 'vue'
import { defaultOffset, offsets, zoneLabel } from './utc-offsets.js'
import { convertInteger, formatTimestamp, parseLocalDate } from './convert.js'

const offset = ref(defaultOffset), unit = ref('s')
const timeSource = ref('stamp'), timeInput = ref(String(Math.floor(Date.now() / 1000)))
const bases = [[2, '二进制'], [8, '八进制'], [10, '十进制'], [16, '十六进制']]
const numberSource = ref(10), numberInput = ref('')

function editTime(source, value) {
  timeSource.value = source
  timeInput.value = value
}
const time = computed(() => {
  const source = timeSource.value, raw = timeInput.value
  const result = { stamp: '', date: '', error: '' }
  result[source] = raw
  if (!raw.trim()) return result
  try {
    if (source === 'stamp') result.date = formatTimestamp(raw, unit.value, offset.value)
    else result.stamp = parseLocalDate(raw, unit.value, offset.value)
  } catch (err) { result.error = err.message }
  return result
})
function currentTime() {
  const ms = Date.now()
  editTime('stamp', String(unit.value === 's' ? Math.floor(ms / 1000) : ms))
}
function editNumber(base, text) {
  numberSource.value = base
  numberInput.value = text
}
const integer = computed(() => {
  const result = { values: {}, error: '' }
  result.values[numberSource.value] = numberInput.value
  if (!numberInput.value.trim()) return result
  try {
    const value = convertInteger(numberInput.value, numberSource.value)
    for (const [base] of bases) if (base !== numberSource.value) result.values[base] = value.toString(base).toUpperCase()
  } catch (err) { result.error = err.message }
  return result
})
</script>

<template>
  <section class="workspace conversions">
    <header class="page-head"><h1>换算</h1></header>
    <section class="conversion-panel" aria-labelledby="time-title">
      <header><h2 id="time-title">时间戳转换</h2><button class="text-button" @click="currentTime">当前时间</button></header>
      <div class="conversion-grid">
        <div class="field"><label for="timestamp">Unix 时间戳</label><div class="joined"><input id="timestamp" :value="time.stamp" @input="editTime('stamp', $event.target.value)" spellcheck="false" autocomplete="off" maxlength="32" :aria-invalid="timeSource === 'stamp' && !!time.error" /><select v-model="unit" aria-label="时间戳单位"><option value="s">秒</option><option value="ms">毫秒</option></select></div></div>
        <div class="field"><label for="local-date">日期时间</label><div class="joined"><input id="local-date" :value="time.date" @input="editTime('date', $event.target.value)" spellcheck="false" autocomplete="off" maxlength="32" :aria-invalid="timeSource === 'date' && !!time.error" /><select v-model="offset" aria-label="计算时区"><option v-for="zone in offsets" :key="zone" :value="zone">{{ zoneLabel(zone) }}</option></select></div></div>
      </div>
      <p v-if="time.error" class="error" role="alert">{{ time.error }}</p>
    </section>
    <section class="conversion-panel" aria-labelledby="base-title">
      <header><h2 id="base-title">数字进制转换</h2></header>
      <div class="conversion-grid"><div v-for="[base, label] in bases" :key="base" class="field"><label :for="`base-${base}`">{{ label }}</label><input :id="`base-${base}`" :value="integer.values[base] || ''" @input="editNumber(base, $event.target.value)" :aria-invalid="base === numberSource && !!integer.error" spellcheck="false" autocomplete="off" /></div></div>
      <p v-if="integer.error" class="error" role="alert">{{ integer.error }}</p>
    </section>
  </section>
</template>

<style scoped>
.conversions { max-width: 1120px; }
.conversion-panel { margin-top: 24px; padding: clamp(18px, 2.5vw, 28px); background: white; border: 1px solid var(--line); border-radius: 14px; }
.conversion-panel header { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 20px; }
.conversion-grid { display: grid; grid-template-columns: minmax(0, .85fr) minmax(0, 1.15fr); gap: 16px; }
input { font: 14px/1.5 ui-monospace, monospace; }
.joined { display: flex; align-items: stretch; border: 1px solid #cfd8cf; border-radius: 7px; }
.joined input { border: none; min-width: 0; flex: 1; }
.joined select { font: inherit; font-size: 13px; color: var(--ink); border: none; border-left: 1px solid var(--line); padding-inline: 6px; border-radius: 0 7px 7px 0; background: #f7f9f6; }
.conversion-panel .error { margin-top: 12px; }
@media (max-width: 1050px) { .conversion-panel:first-of-type .conversion-grid { grid-template-columns: 1fr; } }
@media (max-width: 550px) { .conversion-grid { grid-template-columns: minmax(0, 1fr); } .joined input { padding-inline: 6px; font-size: 13px; } }
</style>
