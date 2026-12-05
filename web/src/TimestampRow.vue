<script setup>
import { computed, onMounted, ref } from 'vue'
import { Trash2 } from 'lucide-vue-next'
import { NSelect } from 'naive-ui'
import { defaultOffset, offsets, zoneLabel } from './utc-offsets.js'
import { formatTimestamp, parseLocalDate } from './convert.js'
const unitOptions = [{ label: '秒', value: 's' }, { label: '毫秒', value: 'ms' }]
const zoneOptions = offsets.map(value => ({ label: zoneLabel(value), value }))
const props = defineProps({ id: Number, position: Number, initial: Boolean, removable: Boolean })
const emit = defineEmits(['remove'])
const offset = defineModel('offset', { type: Number, default: defaultOffset })
const unit = defineModel('unit', { type: String, default: 's' })
const stampInput = ref(null)
const timeSource = ref('stamp'), timeInput = ref(props.initial ? String(Math.floor(Date.now() / 1000)) : '')
onMounted(() => { if (!props.initial) stampInput.value?.focus() })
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
</script>
<template>
  <div class="timestamp-row" role="group" :aria-label="`时间转换第 ${position} 行`">
    <div class="row-header"><span class="row-number">{{ String(position).padStart(2, '0') }}</span><div class="row-actions"><button class="text-button" @click="currentTime">当前时间</button><button v-if="removable" class="icon-button" aria-label="删除此行" title="删除此行" @click="emit('remove')"><Trash2 :size="16" /></button></div></div>
      <div class="conversion-grid">
        <div class="field"><label :for="`timestamp-${id}`">Unix 时间戳</label><div class="joined"><input :id="`timestamp-${id}`" ref="stampInput" :value="time.stamp" @input="editTime('stamp', $event.target.value)" spellcheck="false" autocomplete="off" maxlength="32" :aria-invalid="timeSource === 'stamp' && !!time.error" /><NSelect v-model:value="unit" class="unit-select" :options="unitOptions" filterable :input-props="{ role: 'combobox', 'aria-label': '时间戳单位' }" :node-props="() => ({ role: 'option' })" :consistent-menu-width="false" /></div></div>
        <div class="field"><label :for="`local-date-${id}`">日期时间</label><div class="joined"><input :id="`local-date-${id}`" :value="time.date" @input="editTime('date', $event.target.value)" spellcheck="false" autocomplete="off" maxlength="32" :aria-invalid="timeSource === 'date' && !!time.error" /><NSelect v-model:value="offset" class="zone-select" :options="zoneOptions" filterable :input-props="{ role: 'combobox', 'aria-label': '计算时区' }" :node-props="() => ({ role: 'option' })" /></div></div>
      </div>
      <p v-if="time.error" class="error" role="alert">{{ time.error }}</p>
  </div>
</template>
<style scoped>
.timestamp-row + .timestamp-row { border-top: 1px solid var(--line); margin-top: 20px; padding-top: 20px; }
.row-header { display: flex; align-items: center; justify-content: space-between; margin-bottom: 8px; }
.row-number { color: #64766a; font: 12px/1.5 ui-monospace, monospace; font-variant-numeric: tabular-nums; }
.row-actions { display: flex; align-items: center; gap: 8px; }
.row-actions .icon-button:hover { color: #a43d36; background: #fff1ef; }
.conversion-grid { display: grid; grid-template-columns: minmax(0, .85fr) minmax(0, 1.15fr); gap: 16px; }
input { font: 14px/1.5 ui-monospace, monospace; }
.joined { display: flex; align-items: stretch; border: 1px solid #cfd8cf; border-radius: 7px; }
.joined input { border: none; min-width: 0; flex: 1; }
.joined { align-items: center; }
.unit-select { width: 80px; flex: 0 0 80px; }
.zone-select { width: 132px; flex: 0 0 132px; }
.joined :deep(.n-base-selection) { --n-height: 40px; --n-border: none; --n-border-radius: 0 6px 6px 0; --n-color: #f7f9f6; border-left: 1px solid var(--line); font-size: 13px; }
.joined:focus-within { border-color: var(--green, #285f48); box-shadow: 0 0 0 2px #285f4814; }
.joined input:focus { outline: none; box-shadow: none; }
.field { min-width: 0; }
.error { margin-top: 8px; }
@media (max-width: 1050px) { .conversion-grid { grid-template-columns: 1fr; } }
@media (max-width: 550px) { .conversion-grid { grid-template-columns: minmax(0, 1fr); } .joined input { padding-inline: 6px; font-size: 13px; } }
</style>
