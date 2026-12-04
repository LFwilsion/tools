<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Check, Copy } from 'lucide-vue-next'
import { nextRuns, presets } from './quartz.js'
import { defaultOffset, offsets, zoneLabel } from './utc-offsets.js'

const labels = ['秒', '分', '时', '日', '月', '周', '年']
const weekdays = ['日', '一', '二', '三', '四', '五', '六']
const defaultExpression = presets[0][1]
const expression = ref(defaultExpression), fields = ref(expression.value.split(' '))
const offset = ref(defaultOffset), runs = ref([]), error = ref(''), copyStatus = ref('')
let timer, copyTimer
function parse(value) {
  expression.value = value
  fields.value = value.trim().split(/\s+/)
  calculate()
}
function reset() {
  offset.value = defaultOffset
  parse(defaultExpression)
}
function editField(index, value) {
  const updated = Array.from({ length: 7 }, (_, i) => fields.value[i] || '')
  updated[index] = value.trim()
  fields.value = updated
  expression.value = updated.join(' ').trimEnd()
  calculate()
}
function calculate() {
  clearTimeout(timer)
  copyStatus.value = ''
  try {
    if (fields.value.slice(0, 6).includes('')) throw new Error('请填写完整的秒、分、时、日、月和周字段。')
    runs.value = nextRuns(expression.value, offset.value)
    error.value = ''
    if (runs.value.length && !document.hidden) timer = setTimeout(calculate, Math.min(2147483647, Math.max(20, runs.value[0] - Date.now() + 20)))
  } catch (err) { runs.value = []; error.value = err.message }
}
const display = computed(() => runs.value.map(time => {
  const local = new Date(time + offset.value * 60000)
  const iso = local.toISOString()
  return { time, date: iso.slice(0, 10), clock: iso.slice(11, 19), weekday: `星期${weekdays[local.getUTCDay()]}` }
}))
async function copy() {
  try { await navigator.clipboard.writeText(expression.value.trim()); copyStatus.value = '已复制' }
  catch { copyStatus.value = '请选中表达式后复制' }
  clearTimeout(copyTimer)
  copyTimer = setTimeout(() => { copyStatus.value = '' }, 1600)
}
watch(offset, calculate)
onMounted(() => { calculate(); document.addEventListener('visibilitychange', calculate) })
onBeforeUnmount(() => { clearTimeout(timer); clearTimeout(copyTimer); document.removeEventListener('visibilitychange', calculate) })
</script>

<template>
  <section class="workspace cron-tool">
    <header class="page-head">
      <h1>Cron 表达式</h1>
      <button type="button" class="button secondary" @click="reset">重置</button>
    </header>
    <div class="cron-panel">
      <h2>表达式字段</h2>
      <div class="cron-fields">
        <label v-for="(label, i) in labels" :key="label">{{ label }}<input :aria-label="`${label}字段`" :value="fields[i] || ''" :placeholder="i === 6 ? '可选' : ''" maxlength="96" spellcheck="false" autocomplete="off" @input="editField(i, $event.target.value)" /></label>
      </div>
      <div class="cron-controls">
        <div><label for="cron-expression">Quartz 表达式</label><div class="cron-input"><input id="cron-expression" :value="expression" maxlength="512" spellcheck="false" autocomplete="off" :aria-invalid="Boolean(error)" @input="parse($event.target.value)" @keydown.enter="calculate" /><button class="icon-button" aria-label="复制表达式" title="复制表达式" :disabled="!!error" @click="copy"><component :is="copyStatus === '已复制' ? Check : Copy" :size="16" /></button></div></div>
        <div><label for="cron-zone">计算时区</label><select id="cron-zone" v-model="offset"><option v-for="zone in offsets" :key="zone" :value="zone">{{ zoneLabel(zone) }}</option></select></div>
      </div>
      <p v-if="error" class="error" role="alert">{{ error }}</p><p v-if="copyStatus" class="help" role="status">{{ copyStatus }}</p>
      <div class="cron-presets"><h2>常用定时</h2><div class="preset-list"><button v-for="[name, pattern] in presets" :key="name" :aria-pressed="pattern === expression.trim()" @click="parse(pattern)">{{ name }}</button></div></div>
    </div>
    <section class="cron-preview" aria-labelledby="cron-next"><header><h2 id="cron-next">接下来 8 次触发时间</h2><span>{{ zoneLabel(offset) }}</span></header>
      <ol v-if="display.length"><li v-for="(run, i) in display" :key="run.time"><span class="ordinal" aria-hidden="true">{{ String(i + 1).padStart(2, '0') }}</span><time :datetime="new Date(run.time).toISOString()">{{ run.date }} <strong>{{ run.clock }}</strong></time><span>{{ run.weekday }}</span></li></ol>
      <p v-if="!error && display.length < 8" class="help">{{ display.length ? `该表达式仅剩 ${display.length} 次触发。` : '该表达式没有未来的触发时间。' }}</p>
    </section>
  </section>
</template>

<style scoped>
.cron-tool { max-width: 1080px; }
.cron-panel, .cron-preview { margin-top: 28px; padding: clamp(16px, 2.5vw, 28px); border: 1px solid var(--line); border-radius: 14px; background: #fff; }
.cron-fields { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: 8px; margin: 18px 0 24px; }
.cron-fields label { text-align: center; color: var(--muted); font-size: 12px; }
.cron-fields input, .cron-input input { font: 15px/1.5 ui-monospace, monospace; color: var(--ink); }
.cron-fields input { width: 100%; margin-top: 6px; text-align: center; border: 1px solid var(--line); border-radius: 7px; background: #f8faf7; padding: 8px 1px; }
.cron-controls { display: grid; grid-template-columns: minmax(0, 1fr) minmax(108px, 145px); gap: 16px; }
.cron-controls label, .cron-presets h2 { display: block; font-size: 14px; font-weight: 600; margin-bottom: 8px; }
.cron-input, select { height: 42px; border: 1px solid var(--line); background: white; border-radius: 8px; }
.cron-input { display: flex; align-items: center; padding-right: 3px; }
.cron-input input { width: 100%; min-width: 0; padding: 8px 12px; background: transparent; border: 0; }
.cron-input:focus-within, select:focus-visible { outline: 2px solid #6a9c7f; }
.cron-input input:focus { outline: none; }
select { width: 100%; padding: 0 9px; font: inherit; font-size: 14px; color: var(--ink); }
.cron-presets { margin-top: 24px; }
.preset-list { display: flex; flex-wrap: wrap; gap: 7px; }
.preset-list button { border: 1px solid var(--line); border-radius: 7px; background: #fff; font-size: 13px; padding: 6px 11px; }
.preset-list button:hover, .preset-list button[aria-pressed=true] { background: var(--pale); color: var(--green); }
.cron-preview header, .cron-preview li { display: flex; align-items: center; gap: 14px; }
.cron-preview header { justify-content: space-between; }
.cron-preview header span, .cron-preview li span { color: var(--muted); font-size: 13px; }
.cron-preview ol { padding: 0; margin: 16px 0 0; list-style: none; }
.cron-preview li { padding: 11px 0; border-top: 1px solid var(--line); font-variant-numeric: tabular-nums; }
.cron-preview time { flex: 1; font: 14px/1.5 ui-monospace, monospace; }
.cron-preview time strong { margin-left: 8px; font-weight: 600; }
.cron-preview .ordinal { font-size: 11px; }
@media (max-width: 480px) { .cron-controls { grid-template-columns: 1fr; gap: 12px; } .cron-fields { gap: 4px; } .cron-fields input { font-size: 13px; } .cron-preview li, .cron-preview header { gap: 8px; } .cron-preview time strong { margin-left: 0; } }
</style>
