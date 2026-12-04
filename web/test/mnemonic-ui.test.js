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
const button = (page, name) => page.getByRole('button', { name, exact: true })
const pinField = page => page.getByLabel('PIN 码', { exact: true })
const confirmPin = page => page.getByLabel('确认 PIN 码', { exact: true })
async function openMnemonics(page) {
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}`)
  await page.getByRole('navigation').getByRole('button', { name: /助记词/ }).click()
}
async function paste(field, text) {
  await field.evaluate((el, text) => {
    const data = new DataTransfer()
    data.setData('text/plain', text)
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }))
  }, text)
}

test('mnemonic setup, ordered paste, lazy detail, stale reads, guarded export and fixed expiry', async t => {
  const context = await browser.newContext({ permissions: ['clipboard-read', 'clipboard-write'], viewport: { width: 360, height: 740 } })
  t.after(() => context.close())
  const page = await context.newPage()
  page.setDefaultTimeout(5000)
  const entries = [], bodies = new Map(), errors = []
  let config = null, reads = 0, held, holdNext = false, revokeBody = false
  page.on('pageerror', err => errors.push(err.message))
  await page.route('**/api/**', async route => {
    const req = route.request(), path = new URL(req.url()).pathname.slice(4)
    let json = {}, status = 200
    if (path === '/session') json = { authenticated: true, expiresAt: Date.now() + 3600000, serverTime: Date.now() }
    if (path === '/accounts') json = { accounts: [] }
    if (path === '/mnemonics/setup') { config = req.postDataJSON(); status = 201 }
    else if (path === '/mnemonics' && req.method() === 'GET') json = { entries, config }
    else if (path === '/mnemonics') {
      const { iv, ciphertext, ...entry } = req.postDataJSON()
      entries.push(entry)
      bodies.set(entry.id, { iv, ciphertext })
      status = 201
    } else if (path.startsWith('/mnemonics/')) {
      reads++
      if (holdNext) { held = route; holdNext = false; return }
      if (revokeBody) { status = 401; json = { error: '会话已过期' } }
      else json = bodies.get(path.split('/').pop())
    }
    await route.fulfill({ json, status })
  })
  await openMnemonics(page)
  await button(page, '添加助记词').click()
  const pin = '001234'
  for (const field of [pinField(page), confirmPin(page)]) {
    assert.equal(await field.getAttribute('type'), 'password')
    assert.equal(await field.getAttribute('inputmode'), 'numeric')
  }
  for (const invalid of ['', '12345', '12345a', '１２３４５６', ' 12345']) {
    await pinField(page).fill(invalid)
    await confirmPin(page).fill(invalid)
    await button(page, '设置并解锁').click()
    assert.match(await page.getByRole('alert').innerText(), /6 位/)
    assert.equal(config, null)
  }
  const tooLong = '0012345'
  await page.evaluate(text => navigator.clipboard.writeText(text), tooLong)
  await pinField(page).fill('')
  await pinField(page).press('ControlOrMeta+v')
  await confirmPin(page).fill(pin)
  assert.equal(await pinField(page).inputValue(), tooLong)
  await button(page, '设置并解锁').click()
  assert.match(await page.getByRole('alert').innerText(), /6 位/)
  assert.equal(config, null)
  await pinField(page).fill('')
  await page.evaluate(text => navigator.clipboard.writeText(text), `${pin}\n`)
  await pinField(page).press('ControlOrMeta+v')
  await button(page, '设置并解锁').click()
  assert.match(await page.getByRole('alert').innerText(), /6 位/)
  assert.equal(config, null)
  await pinField(page).fill(pin)
  await confirmPin(page).fill('654321')
  await button(page, '设置并解锁').click()
  assert.match(await page.getByRole('alert').innerText(), /不一致/)
  await confirmPin(page).fill(pin)
  await button(page, '设置并解锁').click()
  await page.getByLabel('平台', { exact: true }).fill('测试平台')
  await page.getByLabel('账号', { exact: true }).fill('测试账号')
  const bulk = page.getByLabel('整组粘贴')
  await bulk.pressSequentially('typed')
  assert.equal(await bulk.inputValue(), '')
  await paste(bulk, '1.Alpha 3.Zulu')
  await page.getByRole('alert').waitFor()
  await paste(bulk, '1.Alpha 2.Zulu 3.Alpha')
  const second = page.getByLabel('第 2 个词', { exact: true })
  await second.pressSequentially('ignored')
  assert.equal(await second.inputValue(), 'Zulu')
  await paste(second, '3.Echo')
  assert.match(await page.getByRole('alert').innerText(), /第 3 个词/)
  await paste(second, '2.Echo')
  await button(page, '核对顺序').click()
  assert.equal(entries.length, 0)
  await button(page, '确认保存').click()
  await button(page, '查看详情').waitFor()
  assert.deepEqual(Object.keys(config).sort(), ['ciphertext', 'iv', 'mode', 'salt'])
  assert.equal(config.mode, 'pin')
  assert.deepEqual(entries, [{ id: entries[0].id, platform: '测试平台', account: '测试账号', count: 3 }])
  const detail = () => button(page, '查看详情').click()
  await detail()
  assert.equal(reads, 0)
  assert.equal(await page.getByText('Alpha', { exact: true }).count(), 0)
  await button(page, '复制整组').click()
  await page.getByText('整组助记词已复制').waitFor()
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), 'Alpha Echo Alpha')
  assert.equal(await page.getByText('Alpha', { exact: true }).count(), 0)
  await button(page, '显示助记词').click()
  await button(page, '复制第 2 个词').click()
  await page.getByText('已复制第 2 个词', { exact: true }).waitFor()
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), 'Echo')
  await button(page, '关闭').click()
  await detail()
  holdNext = true
  const requested = page.waitForRequest(req => req.url().endsWith(`/mnemonics/${entries[0].id}`))
  await button(page, '显示助记词').click()
  await requested
  await button(page, '关闭').click()
  await detail()
  await held.fulfill({ json: bodies.get(entries[0].id) })
  assert.equal(await page.getByText('Echo', { exact: true }).count(), 0)
  const beforeExport = reads
  await button(page, '导出 PNG').click()
  assert.equal(reads, beforeExport)
  assert.equal(await page.getByLabel('包含平台').isChecked(), false)
  assert.equal(await page.getByLabel('包含账号').isChecked(), false)
  await page.getByLabel('包含账号').check()
  const download = page.waitForEvent('download')
  await button(page, '确认导出').click()
  assert.equal((await download).suggestedFilename(), 'mnemonic.png')
  await button(page, '导出 PNG').click()
  assert.equal(await page.getByLabel('包含账号').isChecked(), false)
  await page.evaluate(() => {
    const original = Date.now
    Date.now = () => original() + 300001
    ;[...document.querySelectorAll('dialog button')].find(el => el.textContent.trim() === '确认导出').click()
  })
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  assert.equal(reads, beforeExport + 1)
  await detail()
  await pinField(page).waitFor()
  assert.equal(await confirmPin(page).count(), 0)
  assert.equal(await page.getByText('Echo', { exact: true }).count(), 0)
  await pinField(page).fill('12345')
  await button(page, '解锁').click()
  assert.match(await page.getByRole('alert').innerText(), /6 位/)
  await pinField(page).fill('')
  await page.evaluate(() => navigator.clipboard.writeText('654321'))
  await pinField(page).press('ControlOrMeta+v')
  await page.getByRole('alert').filter({ hasNotText: '6 位' }).waitFor()
  assert.equal(await pinField(page).inputValue(), '')
  await pinField(page).pressSequentially(pin.slice(0, 5))
  assert.equal(await pinField(page).inputValue(), pin.slice(0, 5))
  await pinField(page).pressSequentially(pin.slice(5))
  await button(page, '显示助记词').click()
  await page.getByText('Echo', { exact: true }).waitFor()
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: true })
    document.dispatchEvent(new Event('visibilitychange'))
  })
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  await page.evaluate(() => {
    delete document.hidden
    document.dispatchEvent(new Event('visibilitychange'))
  })
  await page.getByRole('searchbox').fill('missing')
  await page.getByText('没有匹配的记录').waitFor()
  await page.getByRole('searchbox').fill('3')
  await detail()
  assert.equal(await page.getByText('Echo', { exact: true }).count(), 0)
  revokeBody = true
  await button(page, '显示助记词').click()
  await page.getByLabel('访问密码').waitFor()
  assert.equal(await page.getByRole('dialog').count(), 0)
  assert.equal(await page.getByText('测试账号').count(), 0)
  assert.deepEqual(errors, [])
})

test('legacy migration preserves the record and a competing caller must unlock with the winning PIN', async t => {
  // Fixed config and entry encrypted by the original password-based format.
  const oldPassword = 'legacy fixture password'
  const legacyConfig = { salt: 'ru5tIz3KFnnPmGToEleCoA==', iv: 'ONlq9MxdOEKbRSEm', ciphertext: 'UsxXVh8WUys5Cx3b28IAostV69WeU+1mSxbkovj6+dak' }
  const entry = { id: 'd5415ca8-df03-454b-bec8-83f2b38570a6', platform: '旧平台', account: '旧账号', count: 1 }
  const body = { iv: 'UTVRNSEwAJPsmVO3', ciphertext: 'KUhML6VquZTGdYpH25MfXiTjrX+Fode6u+AKQ9o0' }
  let config = legacyConfig, commits = 0, reads = 0
  const attempts = []
  async function legacyPage() {
    const page = await browser.newPage()
    t.after(() => page.close())
    page.setDefaultTimeout(5000)
    await page.route('**/api/**', async route => {
      const request = route.request(), path = new URL(request.url()).pathname.slice(4)
      if (path === '/session') return route.fulfill({ json: { authenticated: true, expiresAt: Date.now() + 3600000, serverTime: Date.now() } })
      if (path === '/accounts') return route.fulfill({ json: { accounts: [] } })
      if (path === '/mnemonics' && request.method() === 'GET') return route.fulfill({ json: { entries: [entry], config } })
      if (path === `/mnemonics/${entry.id}` && request.method() === 'GET') {
        reads++
        return route.fulfill({ json: body })
      }
      if (path === '/mnemonics/pin' && request.method() === 'POST') {
        const payload = request.postDataJSON()
        attempts.push(payload)
        if (config.mode === 'pin' || payload.previousSalt !== config.salt) return route.fulfill({ status: 409, json: { error: '设置已更新' } })
        config = payload.config
        commits++
        return route.fulfill({ json: {} })
      }
      return route.fulfill({ status: 404, json: {} })
    })
    await openMnemonics(page)
    await button(page, '查看详情').click()
    await page.getByLabel('原独立密码').waitFor()
    return page
  }
  async function submitMigration(page, password, pin) {
    await page.getByLabel('原独立密码').fill(password)
    await pinField(page).fill(pin)
    await confirmPin(page).fill(pin)
    await button(page, '设置并解锁').click()
  }
  const winner = await legacyPage(), loser = await legacyPage()
  const winningPin = '000012', losingPin = '000034'
  await submitMigration(winner, 'incorrect password', winningPin)
  await winner.getByRole('alert').waitFor()
  assert.equal(attempts.length, 0)
  assert.equal(reads, 0)

  // Hold the successful response until the locked screen has been checked.
  const winningRequest = winner.waitForEvent('request', req => req.url().endsWith('/mnemonics/pin'))
  let release
  const responseGate = new Promise(resolve => { release = resolve })
  await winner.route('**/api/mnemonics/pin', async route => {
    await responseGate
    await route.fallback()
  })
  await submitMigration(winner, oldPassword, winningPin)
  await winningRequest
  await winner.getByRole('button', { name: '处理中…' }).waitFor()
  assert.equal(await button(winner, '显示助记词').count(), 0)
  assert.equal(await button(winner, '立即锁定').count(), 0)
  release()
  await button(winner, '显示助记词').click()
  await winner.getByText('LegacyWord', { exact: true }).waitFor()

  await submitMigration(loser, oldPassword, losingPin)
  await button(loser, '解锁').waitFor()
  assert.match(await loser.getByRole('alert').innerText(), /当前 PIN 码/)
  assert.equal(await pinField(loser).inputValue(), '')
  assert.equal(await loser.getByLabel('原独立密码').count(), 0)
  assert.equal(await confirmPin(loser).count(), 0)
  assert.equal(await button(loser, '立即锁定').count(), 0)
  assert.equal(reads, 1)
  await pinField(loser).fill(losingPin)
  await loser.getByRole('alert').filter({ hasNotText: '当前 PIN 码' }).waitFor()
  assert.equal(await button(loser, '显示助记词').count(), 0)
  await pinField(loser).fill(winningPin)
  await button(loser, '显示助记词').click()
  await loser.getByText('LegacyWord', { exact: true }).waitFor()
  assert.equal(reads, 2)
  assert.equal(commits, 1)
  assert.equal(attempts.length, 2)
  for (const payload of attempts) {
    assert.deepEqual(Object.keys(payload).sort(), ['config', 'previousSalt'])
    assert.equal(payload.previousSalt, legacyConfig.salt)
    assert.deepEqual(Object.keys(payload.config).sort(), ['ciphertext', 'iv', 'mode', 'salt'])
    assert.equal(payload.config.mode, 'pin')
  }
})
