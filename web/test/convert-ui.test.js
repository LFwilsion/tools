import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { chromium } from 'playwright-core'
import { preview } from 'vite'

let server, browser
before(async () => {
  server = await preview({ preview: { host: '127.0.0.1', port: 0 }, logLevel: 'silent' })
  browser = await chromium.launch({ channel: process.env.CHROME_CHANNEL || 'chrome' })
})
after(async () => {
  await browser?.close()
  if (server) await new Promise(resolve => server.httpServer.close(resolve))
})
async function fixture(t, width = 1200) {
  const context = await browser.newContext({ viewport: { width, height: 900 } })
  t.after(() => context.close())
  const page = await context.newPage()
  page.setDefaultTimeout(3000)
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  t.after(() => assert.deepEqual(errors, []))
  await page.route('**/api/**', route => route.fulfill({ json: new URL(route.request().url()).pathname === '/api/session'
    ? { authenticated: true, expiresAt: Date.now() + 3600000, serverTime: Date.now() } : { accounts: [] } }))
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}`)
  await page.getByRole('button', { name: '换算', exact: true }).click()
  return page
}
async function choose(page, scope, label, option) {
  await scope.getByRole('combobox', { name: label, exact: true }).fill(option)
  await page.getByRole('option', { name: option, exact: true }).click()
}

test('timestamp selectors are themed keyboard-accessible comboboxes', async t => {
  const page = await fixture(t, 360)
  assert.equal(await page.locator('.conversions select').count(), 0)
  const unit = page.getByRole('combobox', { name: '时间戳单位', exact: true })
  await unit.focus()
  await unit.press('Enter')
  await page.getByRole('option', { name: '毫秒', exact: true }).waitFor()
  await unit.press('ArrowDown')
  await unit.press('Enter')
  assert.match(await page.locator('.unit-select').innerText(), /毫秒/)
  await choose(page, page, '计算时区', 'UTC-3:30')
  await page.getByLabel('Unix 时间戳', { exact: true }).fill('0')
  assert.equal(await page.getByLabel('日期时间', { exact: true }).inputValue(), '1969-12-31 20:30:00.000')
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
})

const add = page => page.getByRole('button', { name: '添加时间转换行', exact: true })
const rows = page => page.getByRole('group', { name: /时间转换第/ })

test('new rows inherit only the preceding row unit and timezone', async t => {
  const page = await fixture(t)
  await choose(page, rows(page).first(), '时间戳单位', '毫秒')
  await choose(page, rows(page).first(), '计算时区', 'UTC-3:30')
  await add(page).click()
  assert.match(await rows(page).last().locator('.unit-select').innerText(), /毫秒/)
  assert.match(await rows(page).last().locator('.zone-select').innerText(), /UTC-3:30/)
  await choose(page, rows(page).last(), '计算时区', 'UTC+5:45')
  await add(page).click()
  assert.match(await rows(page).last().locator('.zone-select').innerText(), /UTC\+5:45/)
  assert.match(await rows(page).first().locator('.zone-select').innerText(), /UTC-3:30/)
})

test('any row can be deleted while retaining one row and keyboard focus', async t => {
  const page = await fixture(t)
  await add(page).click()
  await add(page).click()
  for (let index = 0; index < 3; index++) await rows(page).nth(index).getByLabel('Unix 时间戳', { exact: true }).fill(String(index))
  await rows(page).nth(1).getByRole('button', { name: '删除此行' }).click()
  assert.deepEqual(await rows(page).getByLabel('Unix 时间戳', { exact: true }).evaluateAll(inputs => inputs.map(el => el.value)), ['0', '2'])
  assert.equal(await rows(page).last().getByLabel('Unix 时间戳', { exact: true }).evaluate(el => el === document.activeElement), true)
  await rows(page).first().getByRole('button', { name: '删除此行' }).click()
  assert.equal(await rows(page).count(), 1)
  assert.equal(await rows(page).first().getByLabel('Unix 时间戳', { exact: true }).inputValue(), '2')
  assert.equal(await page.getByRole('button', { name: '删除此行' }).count(), 0)
})

test('add appends an empty timestamp row and focuses its input', async t => {
  const page = await fixture(t)
  await page.getByLabel('Unix 时间戳', { exact: true }).fill('0')
  await add(page).click()
  assert.equal(await rows(page).count(), 2)
  assert.equal(await rows(page).first().getByLabel('Unix 时间戳', { exact: true }).inputValue(), '0')
  const stamp = rows(page).last().getByLabel('Unix 时间戳', { exact: true })
  assert.equal(await stamp.inputValue(), '')
  assert.equal(await rows(page).last().getByLabel('日期时间', { exact: true }).inputValue(), '')
  assert.equal(await stamp.evaluate(el => el === document.activeElement), true)
})

test('row conversions, validation and current time are isolated; reload resets rows', async t => {
  const page = await fixture(t, 360)
  await choose(page, page, '计算时区', 'UTC+8')
  await rows(page).first().getByLabel('Unix 时间戳', { exact: true }).fill('0')
  await add(page).click()
  const second = rows(page).last()
  await second.getByLabel('日期时间', { exact: true }).fill('1970-01-01 08:00:01')
  assert.equal(await second.getByLabel('Unix 时间戳', { exact: true }).inputValue(), '1')
  await second.getByLabel('Unix 时间戳', { exact: true }).fill('invalid')
  await second.getByRole('alert').waitFor()
  assert.equal(await rows(page).first().getByRole('alert').count(), 0)
  assert.equal(await rows(page).first().getByLabel('日期时间', { exact: true }).inputValue(), '1970-01-01 08:00:00')
  await second.getByRole('button', { name: '当前时间', exact: true }).click()
  assert.equal(await second.getByRole('alert').count(), 0)
  const now = Number(await second.getByLabel('Unix 时间戳', { exact: true }).inputValue())
  assert.ok(Math.abs(now - Date.now() / 1000) < 5)
  assert.equal(await rows(page).first().getByLabel('Unix 时间戳', { exact: true }).inputValue(), '0')
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
  await page.reload()
  await page.getByRole('button', { name: '换算', exact: true }).click()
  assert.equal(await rows(page).count(), 1)
})
