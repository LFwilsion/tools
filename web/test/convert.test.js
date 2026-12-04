import test from 'node:test'
import assert from 'node:assert/strict'
import { formatTimestamp, parseLocalDate, convertInteger } from '../src/convert.js'

test('timestamp conversion keeps fixed offsets and millisecond precision in both directions', () => {
  assert.equal(formatTimestamp('0', 's', 480), '1970-01-01 08:00:00')
  assert.equal(formatTimestamp('-1', 'ms', -210), '1969-12-31 20:29:59.999')
  assert.equal(parseLocalDate('1969-12-31 20:29:59.999', 'ms', -210), '-1')
  assert.equal(parseLocalDate('1969-12-31 23:59:59.999', 's', 0), '-1')
  const date = '2024-02-29 00:00:01.005'
  assert.equal(formatTimestamp(parseLocalDate(date, 'ms', 345), 'ms', 345), date)
  assert.throws(() => parseLocalDate('2023-02-29 12:00:00', 's', 0))
  assert.throws(() => formatTimestamp('9007199254740993', 'ms', 480))
})

test('signed integer conversion validates the selected base and preserves large values', () => {
  const large = '18446744073709551615'
  assert.equal(convertInteger('FFFFFFFFFFFFFFFF', 16).toString(10), large)
  assert.equal(convertInteger(large, 10).toString(16), 'ffffffffffffffff')
  assert.equal(convertInteger('-0b101', 2), -5n)
  assert.equal(convertInteger('0', 8), 0n)
  assert.throws(() => convertInteger('102', 2))
  assert.throws(() => convertInteger('1.5', 10))
})
