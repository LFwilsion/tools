import test from 'node:test'
import assert from 'node:assert/strict'
import { nextRuns, presets } from '../src/quartz.js'

const start = Date.parse('2026-11-30T15:59:59Z') // Monday 23:59:59 at UTC+8
const times = (expression, offset = 480, from = start) => nextRuns(expression, offset, from).map(time => new Date(time).toISOString())

test('seven presets, eight strictly future runs in the selected offset', () => {
  assert.deepEqual(presets.map(([name]) => name), ['每分钟','每5分钟','每小时','每2小时','每天零点','每天8点','每周一9点'])
  const expected = ['2026-11-30T16:00', '2026-11-30T16:00', '2026-11-30T16:00', '2026-11-30T16:00', '2026-11-30T16:00', '2026-12-01T00:00', '2026-12-07T01:00']
  presets.forEach(([, expr], index) => {
    const values = times(expr)
    assert.equal(values.length, 8)
    assert.equal(values[0], expected[index] + ':00.000Z')
    assert.deepEqual(values, [...new Set(values)].sort())
  })
  assert.equal(times('0 0 8 * * ?', -300)[0], '2026-12-01T13:00:00.000Z')
  assert.equal(times('0 0 8 * * ?', 345)[0], '2026-12-01T02:15:00.000Z')
  assert.equal(times('* * * * * ?', 0, Date.parse('2026-11-30T10:00:00.999Z'))[0], '2026-11-30T10:00:01.000Z')
})

test('Quartz calendar operators, names, ranges, steps and optional year', () => {
  for (const [expr, date] of [
    ['0 0 0 LW * ?', '2026-12-31'], ['0 0 0 L-2 * ?', '2026-12-29'], ['0 0 0 L FEB ?','2027-02-28'],
    ['0 0 0 1W MAY ? 2027', '2027-05-03'], ['0 0 0 ? * 6L','2026-12-25'],
    ['0 0 0 ? * MON#2','2026-12-14'], ['0 0 0 ? * L','2026-12-05'], ['0 0 0 29 FEB ?', '2028-02-29'],
    ['0 0 0 ? JAN,MAR MON-FRI 2030','2030-01-01'], ['0 0 0 1 JAN ? 2101','2101-01-01']
  ]) assert.equal(times(expr, 0)[0]?.slice(0,10), date, expr)
  assert.deepEqual(times('0 0 8 1 1 ? 2030', 0), ['2030-01-01T08:00:00.000Z'])
  assert.deepEqual(times('0 0 8 31 FEB ?', 0), [])
  const minute = times('0 1-9/4 23 * * ?', 0).slice(0,3).map(s=>s.slice(11,16)); assert.deepEqual(minute,['23:01','23:05','23:09'])
})

test('invalid Quartz inputs are rejected', () => {
  for (const expr of ['* * * * *','0 0 0 * * *','0 0 0 ? * ?','? 0 8 * * ?', '61 0 0 * * ?', '0 */0 * * * ?', '0 0 0 ? * 0', '0 0 0 ? * MON#6','0 0 0 0W * ?', '0 0 0 ? * 6L,MON', '0 0 8 1 FOO ?', '0 0 0 * * ? 1969']) assert.throws(() => times(expr), undefined, expr)
})
