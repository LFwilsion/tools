import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { after, before, test } from 'node:test'
import { chromium } from 'playwright-core'
import { preview } from 'vite'

let server, browser
const origin = () => process.env.TOOLS_TEST_ORIGIN || `http://127.0.0.1:${server.httpServer.address().port}`
before(async () => {
  const headers = { 'Content-Security-Policy': "default-src 'self'; script-src 'self'; worker-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'" }
  server = await preview({ preview: { host: '127.0.0.1', port: 0, headers }, logLevel: 'silent' })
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
  await page.goto(origin())
  await page.getByRole('navigation').getByRole('button', { name: /助记词/ }).click()
}
async function pasteImage(field, dataUrl) {
  await field.evaluate((el, dataUrl) => {
    const data = new DataTransfer()
    data.items.add(new File([Uint8Array.from(atob(dataUrl.split(',')[1]), char => char.charCodeAt(0))], 'fixture.png', { type: 'image/png' }))
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }))
  }, dataUrl)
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
  assert.equal(await page.locator('.word-slots').evaluate(grid => getComputedStyle(grid).gridTemplateColumns.split(' ').length), 3)
  assert.equal(await page.locator('.word-slots li').count(), 12)
  const external = [], imageRequests = [], workers = []
  page.on('worker', worker => workers.push(worker.url()))
  await context.route('**/*', route => {
    const url = new URL(route.request().url())
    if (url.origin !== origin()) { external.push(url.origin); return route.abort() }
    imageRequests.push(url.pathname)
    return route.fallback()
  })
  const fixtureWords = ['Alpha', 'Bravo', 'Charlie', 'Delta', 'Echo', 'Foxtrot', 'Golf', 'Hotel', 'India', 'Juliet', 'Kilo', 'Lima']
  const imageFixture = await page.evaluate(words => {
    const canvas = document.createElement('canvas'); canvas.width = 820; canvas.height = 230
    const ctx = canvas.getContext('2d'); ctx.fillStyle = 'white'; ctx.fillRect(0, 0, canvas.width, canvas.height)
    ctx.fillStyle = 'black'; ctx.font = '36px sans-serif'
    words.forEach((word, i) => ctx.fillText(`${i + 1}. ${word}`, 20 + i % 3 * 260, 48 + Math.floor(i / 3) * 53))
    return canvas.toDataURL()
  }, fixtureWords)
  await pasteImage(bulk, imageFixture)
  await page.getByAltText('待核对的原始助记词图片').waitFor()
  assert.equal(await page.getByText(/识别|回填/).count(), 0)
  assert.deepEqual(await page.locator('.word-slots input').evaluateAll(inputs => inputs.map(input => input.value)), Array(12).fill(''))
  await paste(bulk, fixtureWords.join(' '))
  await page.getByLabel('原图', { exact: true }).setInputFiles({ name: 'synthetic.png', mimeType: 'image/png', buffer: Buffer.from(imageFixture.split(',')[1], 'base64') })
  assert.equal(await page.getByLabel('第 2 个词', { exact: true }).inputValue(), 'Bravo')
  assert.equal(await page.getByAltText('待核对的原始助记词图片').getAttribute('src'), imageFixture)
  await button(page, '移除原图').click()
  assert.equal(await page.locator('.source-image').count(), 0)
  await page.getByLabel('词数', { exact: true }).fill('3')
  await page.getByLabel('词数', { exact: true }).press('Tab')
  assert.deepEqual(await page.locator('.word-slots input').evaluateAll(inputs => inputs.map(input => input.value)), fixtureWords.slice(0, 3))
  assert.deepEqual(workers, [])
  assert.equal(imageRequests.some(path => /ocr|traineddata|wasm/i.test(path)), false)
  assert.deepEqual(external, [])
  await bulk.pressSequentially('typed')
  assert.equal(await bulk.inputValue(), '')
  await paste(bulk, '1.Alpha 3.Zulu')
  await page.getByRole('alert').waitFor()
  await paste(bulk, '1.Alpha 2.Zulu 3.Alpha')
  const second = page.getByLabel('第 2 个词', { exact: true })
  await second.fill('Edited')
  assert.equal(await second.inputValue(), 'Edited')
  await second.fill('')
  assert.equal(await page.getByLabel('第 3 个词', { exact: true }).inputValue(), 'Alpha')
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
  assert.equal(await page.getByText('点击词位可复制单词。', { exact: false }).count(), 0)
  assert.equal(await page.getByText('有原图时按原样导出', { exact: false }).count(), 0)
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
  const download = page.waitForEvent('download')
  await button(page, '导出图片').click()
  assert.equal((await download).suggestedFilename(), '测试平台·测试账号.png')
  await page.evaluate(() => { const original = Date.now; Date.now = () => original() + 300001 })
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
  await button(page, '关闭').click()
  await button(page, '添加助记词').click()
  await page.getByLabel('平台', { exact: true }).fill('测试平台')
  await page.getByLabel('账号', { exact: true }).fill('图像测试')
  await pasteImage(bulk, imageFixture)
  await paste(bulk, fixtureWords.join(' '))
  await page.getByAltText('待核对的原始助记词图片').waitFor()
  await button(page, '核对顺序').click()
  await page.getByAltText('用于核对顺序的原始图片').waitFor()
  for (const width of [1200, 360]) {
    await page.setViewportSize({ width, height: 900 })
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false)
    if (process.env.TOOLS_SCREENSHOT_DIR) await page.screenshot({ path: `${process.env.TOOLS_SCREENSHOT_DIR}/mnemonic-manual-${width}.png`, fullPage: true })
  }
  assert.deepEqual(await page.locator('.word-slots strong').allTextContents(), fixtureWords)
  await button(page, '确认保存').click()
  await page.getByText('助记词已保存', { exact: true }).waitFor()
  assert.equal(entries[1]?.account, '图像测试')
  await page.getByRole('searchbox').fill('图像测试')
  await detail()
  assert.equal(await page.getByAltText('原始助记词图片', { exact: true }).count(), 0)
  await button(page, '显示助记词').click()
  await button(page, '隐藏助记词').waitFor()
  assert.equal(await page.getByRole('dialog').locator('img').count(), 1)
  assert.deepEqual(await page.locator('.word-grid strong').allTextContents(), fixtureWords)
  await page.getByAltText('原始助记词图片', { exact: true }).waitFor()
  const originalDownload = page.waitForEvent('download')
  await button(page, '导出图片').click()
  const originalFile = await originalDownload
  assert.equal(originalFile.suggestedFilename(), '测试平台·图像测试.png')
  assert.deepEqual(await readFile(await originalFile.path()), Buffer.from(imageFixture.split(',')[1], 'base64'))
  await button(page, '隐藏助记词').click()
  assert.equal(await page.getByAltText('原始助记词图片', { exact: true }).count(), 0)
  revokeBody = true
  await button(page, '显示助记词').click()
  await page.getByLabel('访问密码').waitFor()
  assert.equal(await page.getByRole('dialog').count(), 0)
  assert.equal(await page.getByText('测试账号').count(), 0)
  assert.deepEqual(errors, [])
})

test('image chooser cancel stays inside the add dialog and normal Escape still closes it', async t => {
  const page = await browser.newPage()
  t.after(() => page.close())
  page.setDefaultTimeout(5000)
  await page.route('**/api/**', route => {
    const path = new URL(route.request().url()).pathname
    const json = path === '/api/session' ? { authenticated: true, expiresAt: Date.now() + 3600000, serverTime: Date.now() } : path === '/api/mnemonics' ? { entries: [], config: null } : { accounts: [] }
    return route.fulfill({ json })
  })
  await openMnemonics(page)
  await button(page, '添加助记词').click()
  await pinField(page).fill('001234'); await confirmPin(page).fill('001234')
  await button(page, '设置并解锁').click()
  await page.getByLabel('平台', { exact: true }).fill('取消测试')
  await page.getByLabel('第 1 个词', { exact: true }).fill('Synthetic')
  const input = page.getByLabel('原图', { exact: true })
  // File-input cancel bubbles; native dialog cancel is a different event target.
  // This is a DOM regression, not OS file-picker automation.
  await input.dispatchEvent('cancel', { bubbles: true })
  assert.equal(await page.getByRole('dialog').count(), 1, 'file-input cancel must not close the add dialog')
  const upload = button(page, '图片上传')
  assert.equal(await upload.count(), 1, 'upload uses the compact named button')
  assert.equal(await input.isVisible(), false)
  assert.equal(await input.getAttribute('accept'), 'image/png,image/jpeg,image/webp')
  for (const key of ['Enter', 'Space']) {
    await upload.focus()
    const choosing = page.waitForEvent('filechooser')
    await upload.press(key)
    const chooser = await choosing
    assert.equal(await chooser.element().getAttribute('id'), 'mnemonic-image')
    await chooser.setFiles([])
    await input.dispatchEvent('cancel', { bubbles: true })
    assert.equal(await page.getByRole('dialog').count(), 1)
  }
  const image = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+a/TkAAAAASUVORK5CYII='
  for (let attempt = 0; attempt < 2; attempt++) {
    await input.setInputFiles({ name: 'synthetic.png', mimeType: 'image/png', buffer: Buffer.from(image.split(',')[1], 'base64') })
    await page.locator('.source-image').waitFor()
    assert.equal(await input.inputValue(), '', 'same file can be chosen again')
    await input.dispatchEvent('cancel', { bubbles: true })
    assert.equal(await page.getByRole('dialog').count(), 1)
    assert.equal(await page.locator('.source-image').getAttribute('src'), image)
    assert.equal(await page.getByLabel('第 1 个词', { exact: true }).inputValue(), 'Synthetic')
    assert.equal(await page.getByLabel('平台', { exact: true }).inputValue(), '取消测试')
  }
  for (const width of [1200, 360]) {
    await page.setViewportSize({ width, height: 900 })
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false)
    if (process.env.TOOLS_SCREENSHOT_DIR) await page.screenshot({ path: `${process.env.TOOLS_SCREENSHOT_DIR}/mnemonic-upload-${width}.png`, fullPage: true })
  }
  await page.keyboard.press('Escape')
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  await button(page, '添加助记词').click()
  await page.getByLabel('平台', { exact: true }).waitFor()
  await input.dispatchEvent('cancel', { bubbles: true })
  await page.evaluate(() => { const now = Date.now; Date.now = () => now() + 300001 })
  await page.getByRole('dialog').waitFor({ state: 'detached' })
})

test('pending original reads cannot restore removed, cancelled or expired images', async t => {
  const page = await browser.newPage()
  t.after(() => page.close())
  await page.route('**/api/**', route => {
    const path = new URL(route.request().url()).pathname
    const json = path === '/api/session' ? { authenticated: true, expiresAt: Date.now() + 3600000, serverTime: Date.now() } : path === '/api/mnemonics' ? { entries: [], config: null } : { accounts: [] }
    return route.fulfill({ json })
  })
  await openMnemonics(page)
  await button(page, '添加助记词').click()
  await pinField(page).fill('001234'); await confirmPin(page).fill('001234')
  await button(page, '设置并解锁').click()
  const image = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+a/TkAAAAASUVORK5CYII='
  const bulk = page.getByLabel('整组粘贴')
  await pasteImage(bulk, image)
  await page.locator('.source-image').waitFor()
  await page.evaluate(() => {
    const original = File.prototype.arrayBuffer
    window.pendingImages = []
    File.prototype.arrayBuffer = function () { return new Promise(resolve => window.pendingImages.push(async () => resolve(await original.call(this)))) }
  })
  const release = () => page.evaluate(async () => { await Promise.all(window.pendingImages.splice(0).map(done => done())); await new Promise(resolve => setTimeout(resolve, 0)) })
  await pasteImage(bulk, image)
  await button(page, '移除原图').click(); await release()
  assert.equal(await page.locator('.source-image').count(), 0)
  await pasteImage(bulk, image)
  await button(page, '取消').click(); await release()
  await button(page, '添加助记词').click()
  assert.equal(await page.locator('.source-image').count(), 0)
  await pasteImage(bulk, image)
  await page.evaluate(() => { const now = Date.now; Date.now = () => now() + 300001 })
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  await release()
  assert.equal(await page.locator('.source-image').count(), 0)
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
