import assert from 'node:assert/strict'
import { before, after, test } from 'node:test'
import { chromium } from 'playwright-core'
import { createServer } from 'vite'
let server, browser
before(async () => {
  server = await createServer({ server: { host: '127.0.0.1', port: 0 }, logLevel: 'silent' })
  await server.listen()
  browser = await chromium.launch({ channel: process.env.CHROME_CHANNEL || 'chrome' })
})
after(async () => { await browser?.close(); await server?.close() })
const button = (page, name) => page.getByRole('button', { name, exact: true })
test('PIN guarded single and filtered bulk deletion, pending guard and expiry', async t => {
  const context = await browser.newContext({ viewport: { width: 360, height: 740 } })
  t.after(() => context.close())
  const page = await context.newPage()
  page.setDefaultTimeout(5000)
  let config, held, heldDetail, calls = []
  let entries = [1, 2, 3].map(n => ({ id: `00000000-0000-4000-8000-00000000000${n}`, platform: n === 3 ? 'Hidden' : 'Fixture', account: `Account ${n}`, count: 1 }))
  await page.route('**/api/**', async route => {
    const req = route.request(), path = new URL(req.url()).pathname.slice(4)
    let json = {}
    if (path === '/session') json = { authenticated: true, expiresAt: Date.now() + 3600000, serverTime: Date.now() }
    else if (path === '/accounts') json = { accounts: [] }
    else if (path === '/mnemonics/setup') config = req.postDataJSON()
    else if (path === '/mnemonics') json = { config: config || null, entries }
    else if (req.method() === 'DELETE' || path === '/mnemonics/delete') {
      calls.push({ method: req.method(), path, body: req.postDataJSON() })
      held = route
      return
    }
    if (path.startsWith('/mnemonics/') && req.method() === 'GET') { heldDetail = route; return }
    await route.fulfill({ json })
  })
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}`)
  await page.getByRole('navigation').getByRole('button', { name: /助记词/ }).click()
  await page.getByRole('button', { name: '删除助记词 Fixture · Account 1', exact: true }).click()
  await page.getByLabel('PIN 码', { exact: true }).fill('001234')
  await page.getByLabel('确认 PIN 码').fill('001234')
  await button(page, '设置并解锁').click()
  await page.getByRole('heading', { name: '删除所选 1 条助记词？' }).waitFor()
  assert.equal(calls.length, 0)
  await page.getByText('助记词及原图将永久删除，无法恢复。', { exact: true }).waitFor()
  await button(page, '取消').click()
  await button(page, '查看详情').first().click()
  const detailRequest = page.waitForRequest(req => req.method() === 'GET' && /mnemonics\//.test(req.url()))
  await button(page, '显示助记词').click()
  await detailRequest
  await button(page, '关闭').click()
  await button(page, '删除助记词 Fixture · Account 1').click()
  await button(page, '删除').click()
  assert.equal(await button(page, '删除中…').isDisabled(), true)
  await page.waitForTimeout(100)
  assert.equal(calls.length, 1)
  assert.equal(calls[0].method, 'DELETE')
  entries = entries.slice(1)
  await held.fulfill({ json: {} })
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  await heldDetail.fulfill({ json: { iv: 'synthetic-stale', ciphertext: 'synthetic-stale' } })
  assert.equal(await page.getByRole('dialog').count(), 0)
  assert.equal(await page.getByText('Account 1', { exact: true }).count(), 0)
  await button(page, '批量删除').click()
  await page.getByLabel('搜索助记词').fill('Fixture')
  await page.getByLabel('全选当前筛选结果').check()
  await page.getByText('已选 1 条', { exact: true }).waitFor()
  await button(page, '删除所选').click()
  await button(page, '删除').click()
  await page.waitForTimeout(100)
  assert.deepEqual(calls[1].body, { ids: [entries[0].id] })
  await held.fulfill({ status: 404, json: { error: '助记词条目不存在' } })
  await page.getByRole('alert').getByText('助记词条目不存在', { exact: true }).waitFor()
  await page.evaluate(() => { const original = Date.now; Date.now = () => original() + 300001 })
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  assert.equal(await page.getByText('已选 1 条', { exact: true }).count(), 0)
  assert.equal(await page.getByRole('checkbox').count(), 0)
  await button(page, '批量删除').click()
  await page.getByLabel('PIN 码', { exact: true }).fill('001234')
  await page.getByLabel('全选当前筛选结果').waitFor()
  await page.getByLabel('全选当前筛选结果').check()
  await page.getByLabel('搜索助记词').fill('Hidden')
  await page.getByText('已选 0 条', { exact: true }).waitFor()
  await page.getByLabel('全选当前筛选结果').check()
  await button(page, '删除所选').click()
  const deletionRequest = page.waitForRequest(req => req.url().endsWith('/mnemonics/delete'))
  await button(page, '删除').click()
  await deletionRequest
  await page.waitForTimeout(100)
  assert.deepEqual(calls[2].body, { ids: [entries[1].id] })
  entries = entries.slice(0, 1)
  await held.fulfill({ json: {} })
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  await page.getByLabel('搜索助记词').fill('')
  await page.getByText('Account 2', { exact: true }).waitFor()
  assert.equal(await page.getByText('Account 3', { exact: true }).count(), 0)
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true)
})
