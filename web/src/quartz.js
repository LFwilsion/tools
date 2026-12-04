export const presets = [
  ['每分钟', '0 * * * * ?'], ['每5分钟', '0 0/5 * * * ?'],
  ['每小时', '0 0 * * * ?'], ['每2小时', '0 0 0/2 * * ?'],
  ['每天零点', '0 0 0 * * ?'], ['每天8点', '0 0 8 * * ?'], ['每周一9点', '0 0 9 ? * MON']
]

const months = 'JAN FEB MAR APR MAY JUN JUL AUG SEP OCT NOV DEC'.split(' ')
const weekdays = 'SUN MON TUE WED THU FRI SAT'.split(' ')
const lastYear = 2199
const dayMs = 86400000

// Expand one bounded field once. A wrapping range keeps its step across the boundary.
function values(text, label, min, max, names = []) {
  const fail = () => { throw new Error(`${label}字段无效，请检查取值（${min}–${max}）、范围和步长。`) }
  function value(raw) {
    const number = /^\d+$/.test(raw) ? Number(raw) : names.indexOf(raw) + 1
    if ((!/^\d+$/.test(raw) && !names.includes(raw)) || number < min || number > max) fail()
    return number
  }
  const result = new Set()
  for (const item of text.split(',')) {
    const [range, stepText, ...extra] = item.split('/')
    const step = stepText === undefined ? 1 : Number(stepText)
    if (extra.length || (stepText !== undefined && !/^\d+$/.test(stepText)) || step < 1 || step > max) fail()
    let start = min, end = max
    if (range !== '*') {
      const [first, last, ...rest] = range.split('-')
      if (rest.length) fail()
      start = value(first)
      end = last !== undefined ? value(last) : stepText === undefined ? start : max
    }
    const width = max - min + 1
    if (end < start && label === '年') fail()
    const distance = (end - start + width) % width
    for (let offset = 0; offset <= distance; offset += step) result.add(min + (start - min + offset) % width)
  }
  return [...result].sort((a, b) => a - b)
}

function dayMatcher(dom, dow) {
  if ((dom === '?') === (dow === '?')) throw new Error('日和周字段中必须有一个为 ?，另一个填写触发规则。')
  if (dow !== '?') {
    // Quartz uses Sunday=1; a standalone L in this field means Saturday.
    if (dow === 'L') dow = '7'
    const special = /^(\d+|[A-Z]{3})(L|#([1-5]))$/.exec(dow)
    if (special) {
      const [target] = values(special[1], '周', 1, 7, weekdays)
      return (day, weekday, length) => weekday + 1 === target && (special[2] === 'L' ? day + 7 > length : Math.ceil(day / 7) === Number(special[3]))
    }
    const allowed = new Set(values(dow, '周', 1, 7, weekdays))
    return (_, weekday) => allowed.has(weekday + 1)
  }
  const last = /^L(?:-(\d+))?(W)?$/.exec(dom)
  const nearest = /^(\d+)W$/.exec(dom)
  if (last || nearest) {
    const offset = Number(last?.[1] || 0), fixed = Number(nearest?.[1])
    if (offset > 30 || (nearest && (fixed < 1 || fixed > 31))) throw new Error('请检查日字段的日期或月末偏移。')
    return (day, weekday, length) => {
      let target = last ? length - offset : fixed
      if (target < 1 || target > length) return false
      if (nearest || last[2]) {
        const targetWeekday = ((weekday + target - day) % 7 + 7) % 7
        if (targetWeekday === 6) target += target === 1 ? 2 : -1
        if (targetWeekday === 0) target += target === length ? -2 : 1
      }
      return day === target
    }
  }
  const allowed = new Set(values(dom, '日', 1, 31))
  return day => allowed.has(day)
}

export function nextRuns(expression, offsetMinutes, now = Date.now()) {
  if (expression.length > 512) throw new Error('表达式过长。')
  const parts = expression.trim().toUpperCase().split(/\s+/)
  if (parts.length !== 6 && parts.length !== 7) throw new Error('Quartz 表达式需要 6 或 7 个字段，依次为秒、分、时、日、月、周和可选的年。')
  const [sec, min, hour, dom, month, dow, year = '*'] = parts
  const seconds = values(sec, '秒', 0, 59), minutes = values(min, '分', 0, 59), hours = values(hour, '时', 0, 23)
  const allowedMonths = values(month, '月', 1, 12, months), years = values(year, '年', 1970, lastYear)
  const matches = dayMatcher(dom, dow)
  const zoneMs = offsetMinutes * 60000
  // Work in the chosen fixed offset's calendar using UTC getters, independent of host DST.
  const localStart = new Date((Math.floor(now / 1000) + 1) * 1000 + zoneMs)
  const startDay = Date.UTC(localStart.getUTCFullYear(), localStart.getUTCMonth(), localStart.getUTCDate())
  const runs = []
  for (const y of years) {
    if (y < localStart.getUTCFullYear()) continue
    for (const m of allowedMonths) {
      const first = Date.UTC(y, m - 1, 1), end = Date.UTC(y, m, 1)
      const length = (end - first) / dayMs
      for (let date = Math.max(first, startDay); date < end; date += dayMs) {
        if (!matches((date - first) / dayMs + 1, new Date(date).getUTCDay(), length)) continue
        const earliest = Math.max(0, (localStart.getTime() - date) / 1000)
        for (const h of hours) {
          if ((h + 1) * 3600 <= earliest) continue
          for (const minute of minutes) {
            const base = h * 3600 + minute * 60
            if (base + 60 <= earliest) continue
            for (const s of seconds) {
              if (base + s < earliest) continue
              runs.push(date + (base + s) * 1000 - zoneMs)
              if (runs.length === 8) return runs
            }
          }
        }
      }
    }
  }
  return runs
}
