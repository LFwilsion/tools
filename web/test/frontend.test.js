import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { chromium } from 'playwright-core'
import { preview } from 'vite'
import QRCode from 'qrcode'
import jsQR from 'jsqr'
import { PNG } from 'pngjs'
import { unzipSync } from 'fflate'

let server, browser, origin
before(async () => {
  server = await preview({ preview: { host: '127.0.0.1', port: 0 }, logLevel: 'silent' })
  origin = `http://127.0.0.1:${server.httpServer.address().port}`
  browser = await chromium.launch({ channel: process.env.CHROME_CHANNEL || 'chrome', headless: true })
})
after(async () => {
  await browser?.close()
  if (server) await new Promise(resolve => server.httpServer.close(resolve))
})

async function fixture(t, { sessionMs = 60000, mobile = false, initialAccounts = [] } = {}) {
  const context = await browser.newContext({ permissions: ['clipboard-read', 'clipboard-write'], viewport: mobile ? { width: 360, height: 740 } : { width: 1200, height: 800 } })
  t.after(() => context.close())
  const page = await context.newPage()
  const calls = [], accounts = [...initialAccounts], errors = []
  let expiresAt, authenticated = false, failReads = false, ttl = 30
  page.on('pageerror', err => errors.push(err.message))
  t.after(() => assert.deepEqual(errors, []))
  await page.route('**/api/**', async route => {
    const req = route.request(), path = new URL(req.url()).pathname.slice(4), method = req.method()
    const body = req.postDataJSON(), now = Math.floor(Date.now() / 1000)
    calls.push({ path, method, body, contentType: req.headers()['content-type'] })
    let json = {}, status = 200
    if (path === '/session') json = { authenticated, expiresAt, serverTime: Date.now() }
    else if (path === '/login') {
      authenticated = body.username === 'test-admin' && body.password === 'test-password'
      if (authenticated) expiresAt = Date.now() + sessionMs
      if (!authenticated) { status = 401; json = { error: '账号或密码不正确' } }
    }
    else if (!authenticated) { status = 401; json = { error: '会话已过期' } }
    else if (path === '/logout') authenticated = false
    else if (path === '/accounts' && method === 'GET') {
      if (failReads) { status = 503; json = { error: '暂时无法读取' } }
      else json = { accounts: accounts.map(row => ({ ...row, code: '123456', expiresAt: now + ttl, period: 30 })), serverTime: now }
    } else if (path === '/accounts' && method === 'POST') accounts.push({ id: String(accounts.length + 1), issuer: body.issuer, account: body.account, origins: body.origins })
    else if (method === 'PATCH') Object.assign(accounts[0], body)
    else if (method === 'DELETE') accounts.shift()
    else if (path === '/import/preview') json = { candidates: ['new', 'duplicate', 'conflict'].map((status, index) => ({ index, issuer: '测试服务', account: `user${index}`, status })) }
    else if (path === '/export' && method === 'POST') json = { pages: exportPages(body.ids, body.format) }
    else if (path === '/import') json = { imported: body.selections.length }
    await route.fulfill({ status, json })
  })
  await page.goto(origin)
  assert.equal(await page.title(), 'Tools')
  await page.getByLabel('管理员账号').waitFor()
  assert.equal(await page.getByLabel('工具导航').count(), 0)
  await page.getByLabel('管理员账号').fill('test-admin')
  await page.getByLabel('访问密码').fill('test-password')
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await page.getByRole('button', { name: '添加账号', exact: true }).waitFor()
  assert.equal(await page.getByLabel('工具导航').isVisible(), true)
  return { page, calls, accounts, expireReads() { failReads = true }, setTtl(value) { ttl = value }, revoke() { authenticated = false } }
}
const button = (page, name) => page.getByRole('button', { name, exact: true })
const qrFile = async (name, value) => ({ name, mimeType: 'image/png', buffer: await QRCode.toBuffer(value, { width: 640 }) })
test('conversion menu updates both directions, fixed offsets and exact integers on mobile', async t => {
  const { page } = await fixture(t, { mobile: true })
  await button(page, '换算').click()
  const stamp = page.getByLabel('Unix 时间戳'), date = page.getByLabel('日期时间')
  const zone = page.getByLabel('计算时区')
  assert.match(await page.locator('.zone-select').innerText(), /UTC\+8/)
  await stamp.fill('0')
  assert.equal(await date.inputValue(), '1970-01-01 08:00:00')
  await zone.fill('UTC-3:30')
  await page.getByRole('option', { name: 'UTC-3:30', exact: true }).click()
  assert.equal(await date.inputValue(), '1969-12-31 20:30:00')
  await page.getByLabel('时间戳单位').fill('毫秒')
  await page.getByRole('option', { name: '毫秒', exact: true }).click()
  await date.fill('1969-12-31 20:29:59.999')
  assert.equal(await stamp.inputValue(), '-1')
  await date.fill('2023-02-29 00:00:00')
  await page.getByRole('alert').waitFor()
  assert.equal(await stamp.inputValue(), '')
  await button(page, '当前时间').click()
  assert.equal(await page.getByRole('alert').count(), 0)
  const binary = page.getByLabel('二进制', { exact: true })
  await page.getByLabel('十六进制').fill('-FFFFFFFFFFFFFFFF')
  assert.equal(await page.getByLabel('十进制', { exact: true }).inputValue(), '-18446744073709551615')
  await binary.fill('102')
  assert.equal(await page.getByLabel('八进制').inputValue(), '')
  await binary.fill('101')
  assert.equal(await page.getByLabel('八进制').inputValue(), '5')
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
})

test('Cron menu previews eight times, synchronizes fields, timezone and presets', async t => {
  const { page } = await fixture(t, { mobile: true })
  await button(page, 'Cron 表达式').click()
  const tool = page.locator('.cron-tool'), times = tool.locator('li time')
  assert.equal(await tool.getByLabel('计算时区').inputValue(), '480')
  for (const name of ['每分钟', '每5分钟', '每小时', '每2小时', '每天零点', '每天8点', '每周一9点']) {
    await button(page, name).click()
    assert.equal(await times.count(), 8)
  }
  assert.equal(await tool.getByLabel('周字段').inputValue(), 'MON')
  assert.ok((await tool.locator('li').allTextContents()).every(text => text.includes('09:00:00') && text.includes('星期一')))
  const expression = tool.getByLabel('Quartz 表达式')
  await expression.fill('0 0 8 1 1 ? 2099')
  assert.equal(await times.count(), 1)
  assert.equal(await times.first().getAttribute('datetime'), '2099-01-01T00:00:00.000Z')
  await tool.getByLabel('计算时区').selectOption('-300')
  assert.equal(await times.first().getAttribute('datetime'), '2099-01-01T13:00:00.000Z')
  await tool.getByLabel('时字段').fill('9')
  assert.equal(await expression.inputValue(), '0 0 9 1 1 ? 2099')
  await button(page, '复制表达式').click()
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), await expression.inputValue())
  await expression.fill('* * * * *')
  await tool.getByRole('alert').waitFor()
  assert.equal(await times.count(), 0)
  await button(page, '重置').click({ timeout: 2000 })
  assert.equal(await expression.inputValue(), '0 * * * * ?')
  assert.equal(await tool.getByLabel('计算时区').inputValue(), '480')
  assert.equal(await tool.getByLabel('年字段').inputValue(), '')
  assert.equal(await button(page, '每分钟').getAttribute('aria-pressed'), 'true')
  assert.equal(await tool.getByRole('alert').count(), 0)
  assert.equal(await times.count(), 8)
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
  await button(page, '谷歌验证码').click()
  await button(page, '添加账号').waitFor()
})

const exampleSecret = 'A'.repeat(16)

// Small fixture messages use single-byte protobuf lengths and varints.
function migrationImageUri(batchIndex, names, batchSize = 2) {
  const field = (tag, value) => [tag, value.length, ...value]
  const accounts = names.flatMap(name => field(10, [
    ...field(10, Buffer.from('example-seed')), ...field(18, Buffer.from(name)),
    ...field(26, Buffer.from('Example')), 32, 1, 40, 1, 48, 2
  ]))
  const payload = Buffer.from([...accounts, 16, 1, 24, batchSize, 32, batchIndex, 40, 42])
  return `otpauth-migration://offline?data=${encodeURIComponent(payload.toString('base64'))}`
}

const exportAccounts = [1, 2, 3, 4].map(id => ({ id, issuer: 'Example', account: `test-user-${id}` }))
function exportPages(ids, format) {
  if (format === 'standard') return ids.map(id => ({ label: `Example / test-user-${id}`, uri: `otpauth://totp/Example:test-user-${id}?secret=${exampleSecret}` }))
  return [ids.slice(0, 2), ids.slice(2)].filter(group => group.length).map((group, i, groups) => ({ label: `迁移组 ${i + 1}`, uri: migrationImageUri(i, group.map(id => `user${id}`), groups.length) }))
}
async function downloadFile(page, name, filename) {
  const [download] = await Promise.all([page.waitForEvent('download'), button(page, name).click()])
  assert.equal(download.suggestedFilename(), filename)
  const chunks = []
  for await (const chunk of await download.createReadStream()) chunks.push(chunk)
  return Buffer.concat(chunks)
}
function decodePng(bytes) {
  const image = PNG.sync.read(Buffer.from(bytes))
  return jsQR(image.data, image.width, image.height)?.data
}

test('row export requires disclosure before requesting a scannable PNG and locks on expiry', async t => {
  const { page, calls } = await fixture(t, { mobile: true, initialAccounts: exportAccounts })
  const rowExport = page.locator('.account-row').nth(1).getByRole('button', { name: '导出账号' })
  await rowExport.focus()
  await page.keyboard.press('Enter')
  const dialog = page.getByRole('dialog')
  await dialog.getByText(/任何人.*验证码/).waitFor({ timeout: 3000 })
  assert.equal(calls.some(c => c.path === '/export'), false)
  await button(page, '生成二维码').click()
  await dialog.getByText('Example / test-user-2', { exact: true }).waitFor()
  const preview = dialog.getByRole('img', { name: '账号导出二维码' })
  await preview.evaluate(image => image.decode())
  assert.ok(await preview.evaluate(image => image.naturalWidth > 0 && image.clientWidth > 0))
  const png = await downloadFile(page, '下载当前 PNG', 'authenticator-standard-001.png')
  assert.equal(decodePng(png), exportPages([2], 'standard')[0].uri)
  assert.deepEqual(calls.find(c => c.path === '/export').body, { ids: [2], format: 'standard' })
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true)
  const downloadEvents = []
  page.on('download', file => downloadEvents.push(file))
  await page.evaluate(() => {
    const previous = Date.now
    Date.now = () => previous() + 120000
    document.querySelector('dialog .download-png').click()
  })
  await page.getByLabel('访问密码').waitFor()
  assert.equal(await dialog.count(), 0)
  assert.equal(downloadEvents.length, 0)
})

for (const format of ['standard', 'migration']) {
  test(`bulk ${format} export downloads every selected QR page in order`, async t => {
    const { page, calls } = await fixture(t, { initialAccounts: exportAccounts })
    await button(page, '批量导出').click()
    assert.equal(await button(page, '生成二维码').isDisabled(), true)
    await page.getByRole('checkbox', { name: '全选账号' }).check()
    await page.getByRole('checkbox', { name: /test-user-2/ }).uncheck()
    if (format === 'migration') await page.getByLabel('Google 验证器迁移码').check()
    await button(page, '生成二维码').click()
    const ids = [1, 3, 4], pages = exportPages(ids, format)
    await page.getByText(pages[0].label, { exact: true }).waitFor()
    assert.equal(await button(page, '上一页').isDisabled(), true)
    await button(page, '下一页').click()
    await page.getByText(pages[1].label, { exact: true }).waitFor()
    const png = await downloadFile(page, '下载当前 PNG', `authenticator-${format}-002.png`)
    assert.equal(decodePng(png), pages[1].uri)
    const zip = await downloadFile(page, '下载全部 PNG（ZIP）', `authenticator-${format}.zip`)
    const entries = unzipSync(zip)
    assert.deepEqual(Object.keys(entries), pages.map((_, i) => `authenticator-${format}-${String(i + 1).padStart(3, '0')}.png`))
    for (const [index, bytes] of Object.values(entries).entries()) assert.equal(decodePng(bytes), pages[index].uri)
    assert.deepEqual(calls.filter(c => c.path === '/export').map(c => [c.method, c.body]), [['POST', { ids, format }]])
    await page.keyboard.press('Escape')
    await page.getByRole('dialog').waitFor({ state: 'detached' })
    assert.equal(await button(page, '批量导出').evaluate(el => el === document.activeElement), true)
  })
}

test('single migration PNG and a one-page bulk migration ZIP use the same local QR workflow', async t => {
  const { page, calls } = await fixture(t, { initialAccounts: exportAccounts.slice(0, 2) })
  const rowExport = page.locator('.account-row').first().getByRole('button', { name: '导出账号' })
  await rowExport.click()
  await page.getByLabel('Google 验证器迁移码').check()
  await button(page, '生成二维码').click()
  const png = await downloadFile(page, '下载当前 PNG', 'authenticator-migration-001.png')
  assert.equal(decodePng(png), exportPages([1], 'migration')[0].uri)
  await button(page, '关闭').click()
  await button(page, '批量导出').click()
  await page.getByRole('checkbox', { name: '全选账号' }).check()
  await page.getByLabel('Google 验证器迁移码').check()
  await button(page, '生成二维码').click()
  const entries = unzipSync(await downloadFile(page, '下载全部 PNG（ZIP）', 'authenticator-migration.zip'))
  assert.deepEqual(Object.keys(entries), ['authenticator-migration-001.png'])
  assert.equal(decodePng(entries['authenticator-migration-001.png']), exportPages([1, 2], 'migration')[0].uri)
  assert.equal(await button(page, '下一页').count(), 0)
  assert.deepEqual(calls.filter(c => c.path === '/export').map(c => c.body.ids), [[1], [1, 2]])
})

test('a revoked session cannot export and the login screen clears the selection', async t => {
  const { page, revoke } = await fixture(t, { initialAccounts: exportAccounts })
  let rejectedExports = 0, downloads = 0
  page.on('download', () => downloads++)
  // Revoke at the export boundary so background polling cannot remove the button first.
  await page.route('**/api/export', async route => {
    revoke()
    rejectedExports++
    await route.fulfill({ status: 401, json: { error: '会话已过期' } })
  })
  await button(page, '批量导出').click()
  await page.getByRole('checkbox', { name: '全选账号' }).check()
  await button(page, '生成二维码').click()
  await page.getByLabel('访问密码').waitFor()
  assert.equal(rejectedExports, 1)
  assert.equal(downloads, 0)
  assert.equal(await page.getByRole('dialog').count(), 0)
  assert.equal(await page.getByText('test-user-1').count(), 0)
})

test('background revocation closes the export dialog before any export request', async t => {
  const { page, calls, revoke } = await fixture(t, { initialAccounts: exportAccounts })
  await button(page, '批量导出').click()
  await page.getByRole('checkbox', { name: '全选账号' }).check()
  revoke()
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await page.getByLabel('访问密码').waitFor()
  assert.equal(await page.getByRole('dialog').count(), 0)
  assert.equal(await button(page, '生成二维码').count(), 0)
  assert.equal(await page.getByText('test-user-1').count(), 0)
  assert.equal(calls.filter(call => call.path === '/export').length, 0)
})

test('manual add, copy, search, edit, delete and lock', async t => {
  const { page, calls } = await fixture(t, { mobile: true })
  await button(page, '添加账号').click()
  await page.getByLabel('服务名称').fill('Example')
  await page.getByLabel('账号名称').fill('alice')
  await page.getByLabel('密钥').fill(exampleSecret)
  await button(page, '保存').click()
  await page.getByText('123 456', { exact: true }).click()
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), '123456')
  await page.evaluate(() => navigator.clipboard.writeText(''))
  await button(page, '复制验证码').click()
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), '123456')
  await page.getByRole('searchbox').fill('absent')
  await page.getByText('没有匹配的账号').waitFor()
  await page.getByRole('searchbox').fill('ALICE')
  await button(page, '编辑账号').click()
  assert.equal(await page.getByLabel('新密钥（可选）').inputValue(), '')
  const accountField = page.getByLabel('账号名称')
  await accountField.click()
  assert.ok(await accountField.evaluate(el => el === document.activeElement), 'clicked account input must retain keyboard focus')
  await page.keyboard.press('ControlOrMeta+a')
  await page.keyboard.type('bob')
  assert.equal(await accountField.inputValue(), 'bob')
  await button(page, '保存').click()
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  await button(page, '清空搜索').click()
  await page.getByText('bob', { exact: true }).waitFor()
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true)
  await button(page, '删除账号').click()
  await button(page, '确认删除').click()
  await page.getByText('暂无账号', { exact: true }).waitFor()
  await button(page, '退出').click()
  await page.getByLabel('访问密码').waitFor()
  assert.equal(await page.getByLabel('工具导航').count(), 0)
  assert.deepEqual(calls.find(c => c.method === 'PATCH').body, { issuer: 'Example', account: 'bob' })
  assert.equal(calls.find(c => c.method === 'DELETE').contentType, undefined)
  assert.ok(calls.filter(c => ['POST', 'PATCH'].includes(c.method)).every(c => c.contentType.startsWith('application/json')))
})

test('site bindings preview exact origins, reject unsafe URLs and clear on edit', async t => {
  const { page, calls } = await fixture(t)
  const sites = page.getByLabel('填充网址（可选）')
  const save = button(page, '保存')
  await button(page, '添加账号').click()
  assert.equal(await sites.count(), 1)
  await page.getByLabel('账号名称').fill('alice')
  await page.getByLabel('密钥').fill(exampleSecret)
  for (const invalid of ['http://login.example', 'http://localhost.example', 'http://127.example', 'ftp://login.example', 'https://*.example', 'https://%2a.example', 'https://user@login.example', 'https://@login.example', '随便写']) {
    await sites.fill(`https://good.example\n${invalid}`)
    assert.equal(await save.isDisabled(), true, invalid)
    assert.match(await page.getByRole('alert').innerText(), /第 2 行/)
  }
  const origins = ['https://login.example', 'https://login.example:8443', 'http://localhost:3000', 'http://127.0.0.2', 'http://[::1]']
  await sites.fill([' https://LOGIN.example:443/signin?from=home#code ', '', 'https://login.example/again', ...origins.slice(1)].join('\n'))
  for (const site of origins) await page.getByText(site, { exact: true }).waitFor()
  await save.click()
  await button(page, '编辑账号').click()
  assert.deepEqual(calls.find(c => c.path === '/accounts' && c.method === 'POST').body.origins, origins)
  assert.equal(await sites.inputValue(), origins.join('\n'))
  await sites.fill('')
  await save.click()
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  assert.deepEqual(calls.find(c => c.method === 'PATCH').body.origins, [])
  await button(page, '编辑账号').click()
  assert.equal(await sites.inputValue(), '')
  await sites.fill('https://discard.example')
  await button(page, '取消').click()
  await button(page, '添加账号').click()
  assert.equal(await sites.inputValue(), '')
})

test('decode an authenticator image from paste and import multiple migration images', async t => {
  const { page, calls } = await fixture(t)
  const uri = `otpauth://totp/Example%3Aalice?secret=${exampleSecret}`
  await button(page, '添加账号').click()
  await button(page, '二维码').click()
  const file = await qrFile('account.png', uri)
  await page.evaluate(base64 => {
    const dt = new DataTransfer()
    dt.items.add(new File([Uint8Array.from(atob(base64), c => c.charCodeAt(0))], 'account.png', { type: 'image/png' }))
    document.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true }))
  }, file.buffer.toString('base64'))
  await page.getByLabel('账号名称').fill('override')
  await page.getByLabel('填充网址（可选）').fill('https://login.example/path')
  await button(page, '保存').click()
  await page.getByText('override', { exact: true }).waitFor()
  assert.equal(calls.find(c => c.path === '/accounts' && c.method === 'POST').body.uri, uri)
  assert.deepEqual(calls.find(c => c.path === '/accounts' && c.method === 'POST').body.origins, ['https://login.example'])
  await button(page, '导入').click()
  assert.equal(await page.getByLabel('填充网址（可选）').count(), 0)
  const uris = [migrationImageUri(0, ['user0', 'user1']), migrationImageUri(1, ['user2'])]
  await page.locator('input[type=file]').setInputFiles(await Promise.all(uris.map((u, i) => qrFile(`${i}.png`, u))))
  await page.getByText('user2', { exact: true }).waitFor()
  assert.deepEqual(calls.find(c => c.path === '/import/preview').body, { uris })
  const boxes = page.getByRole('dialog').getByRole('checkbox')
  assert.equal(await boxes.nth(0).isChecked(), true)
  assert.equal(await boxes.nth(1).isDisabled(), true)
  assert.equal(await boxes.nth(2).isChecked(), false)
  await boxes.nth(2).check()
  await button(page, '确认导入').click()
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  assert.deepEqual(calls.find(c => c.path === '/import').body, { uris, selections: [{ index: 0, allowConflict: false }, { index: 2, allowConflict: true }] })
})

test('fixed deadline clears an open secret even after foreground input', async t => {
  const { page, calls } = await fixture(t, { sessionMs: 2000 })
  await button(page, '添加账号').click()
  await page.getByLabel('密钥').fill('TEMPORARYSECRET')
  await page.getByLabel('访问密码').waitFor({ timeout: 6000 })
  assert.equal(await page.getByRole('dialog').count(), 0)
  assert.equal(await page.locator('input[value="TEMPORARYSECRET"]').count(), 0)
  assert.equal(calls.filter(c => c.path === '/activity').length, 0)
})

test('a server-side expiry closes the dialog and removes account data', async t => {
  const f = await fixture(t)
  await button(f.page, '添加账号').click()
  await f.page.getByLabel('账号名称').fill('private-account')
  await f.page.getByLabel('密钥').fill(exampleSecret)
  f.revoke()
  // Resume triggers the same server-side session check even if a background
  // request has already closed the dialog before another click can land.
  await f.page.evaluate(() => window.dispatchEvent(new Event('pageshow')))
  await f.page.getByLabel('访问密码').waitFor()
  assert.equal(await f.page.getByLabel('工具导航').count(), 0)
  assert.equal(await f.page.getByRole('dialog').count(), 0)
  assert.equal(await f.page.getByText('private-account').count(), 0)
})

test('keyboard opens and dismisses dialogs and a clock jump locks the page before a mutation', async t => {
  const { page, calls } = await fixture(t)
  const add = button(page, '添加账号')
  await add.focus()
  await page.keyboard.press('Enter')
  await page.getByRole('dialog').waitFor()
  await page.keyboard.press('Escape')
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  assert.equal(await add.evaluate(el => el === document.activeElement), true)
  await page.keyboard.press('Enter')
  await page.getByLabel('账号名称').fill('suspended')
  await page.getByLabel('密钥').fill(exampleSecret)
  await page.evaluate(() => {
    const original = Date.now
    Date.now = () => original() + 120000
    document.querySelector('button[type=submit]').click()
  })
  await page.getByLabel('访问密码').waitFor()
  assert.equal(calls.some(c => c.path === '/accounts' && c.method === 'POST'), false)
})

test('expired code cannot be copied while the refresh endpoint is unavailable', async t => {
  const f = await fixture(t)
  f.setTtl(2)
  await button(f.page, '添加账号').click()
  await f.page.getByLabel('账号名称').fill('expiring')
  await f.page.getByLabel('密钥').fill(exampleSecret)
  await button(f.page, '保存').click()
  await button(f.page, '复制验证码').waitFor()
  f.expireReads()
  await f.page.waitForFunction(() => !document.querySelector('.digits:enabled, button[aria-label="复制验证码"]:enabled') && !document.body.innerText.includes('123 456'))
})
