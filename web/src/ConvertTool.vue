<script setup>
import { computed, nextTick, ref } from 'vue'
import { Plus } from 'lucide-vue-next'
import { defaultOffset } from './utc-offsets.js'
import TimestampRow from './TimestampRow.vue'
import { convertInteger } from './convert.js'

let nextId = 1
const rows = ref([{ id: nextId++, initial: true, unit: 's', offset: defaultOffset }])
function addRow() {
  const previous = rows.value.at(-1)
  rows.value.push({ id: nextId++, initial: false, unit: previous.unit, offset: previous.offset })
}
async function removeRow(id) {
  if (rows.value.length <= 1) return
  const index = rows.value.findIndex(row => row.id === id)
  rows.value.splice(index, 1)
  const target = rows.value[Math.min(index, rows.value.length - 1)]
  await nextTick()
  document.getElementById(`timestamp-${target.id}`)?.focus()
}
const bases = [[2, '二进制'], [8, '八进制'], [10, '十进制'], [16, '十六进制']]
const numberSource = ref(10), numberInput = ref('')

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
      <header><h2 id="time-title">时间戳转换</h2><button class="icon-button add-row" aria-label="添加时间转换行" title="添加时间转换行" @click="addRow"><Plus :size="20" /></button></header>
      <TimestampRow v-for="(row, index) in rows" :key="row.id" :id="row.id" :position="index + 1" :initial="row.initial" :removable="rows.length > 1" @remove="removeRow(row.id)" v-model:unit="row.unit" v-model:offset="row.offset" />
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