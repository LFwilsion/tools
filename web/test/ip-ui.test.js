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
async function fixture(t, { width = 1200, ipv6Fails = false } = {}) {
  const context = await browser.newContext({ viewport: { width, height: 900 }, permissions: ['clipboard-read', 'clipboard-write'] })
  t.after(() => context.close())
  const page = await context.newPage(), calls = [], errors = []
  page.setDefaultTimeout(3000)
  page.on('pageerror', error => errors.push(error.message))
  t.after(() => assert.deepEqual(errors, []))
  await page.addInitScript(() => {
    window.externalOptions = []
    const original = window.fetch
    window.fetch = (url, options) => {
      if (String(url).includes('ident.me') || String(url).includes('ip.sb')) window.externalOptions.push({ url, credentials: options.credentials, cache: options.cache, referrerPolicy: options.referrerPolicy })
      return original(url, options)
    }
  })
  await page.route('https://*.ident.me/**', async route => {
    calls.push(route.request().url())
    if (ipv6Fails && route.request().url().includes('6.ident.me')) return route.abort('failed')
    return route.fulfill({ body: route.request().url().includes('6.ident.me') ? '2001:db8::1234' : '192.0.2.10' })
  })
  await page.route('**/api/**', route => route.fulfill({ json: new URL(route.request().url()).pathname === '/api/session'
    ? { authenticated: true, expiresAt: Date.now() + 3600000, serverTime: Date.now() } : { accounts: [] } }))
  await page.route('https://*.ip.sb/**', r => r.abort('failed'))
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}`)
  await button(page, '换算').waitFor()
  return { page, calls }
}

const result = (ip, extra = {}) => ({ ip, type: ip.includes(':') ? 'IPv6' : 'IPv4', scope: 'public', country: '测试国家', region: '测试地区', city: '测试城市', isp: '测试网络', organization: '测试组织', asn: 'AS64500', timezone: 'Asia/Shanghai', source: 'ipwho.is', queriedAt: '2026-12-06T00:00:00Z', ...extra })
const query = page => page.getByRole('region', { name: 'IP 查询', exact: true })

test('detection uses ident.me and falls back to IP.SB without contacting failed ipify', async t => {
  const { page, calls } = await fixture(t)
  await page.route('https://*.ident.me/**', r => r.abort('failed'))
  await page.route('https://4.ident.me/**', r => { calls.push(r.request().url()); return r.fulfill({ body: '999.2.3.4' }) })
  await page.route('https://6.ident.me/**', r => r.abort('failed'))
  await page.route('https://api-ipv4.ip.sb/**', r => { calls.push(r.request().url()); return r.fulfill({ body: '192.0.2.42\n' }) })
  await page.route('https://api-ipv6.ip.sb/**', r => r.abort('failed'))
  await button(page, 'IP').click()
  await page.getByText('192.0.2.42', { exact: true }).waitFor()
  assert.match(await page.locator('.ip-row').first().innerText(), /IP.SB/)
  assert.deepEqual(calls.filter(u => u.includes('4.ident') || u.includes('ipv4.ip.sb')), ['https://4.ident.me/', 'https://api-ipv4.ip.sb/ip'])
})


test('HTTP error cancels an unfinished response and continues with the fallback', async t => {
  const { page } = await fixture(t)
  await page.evaluate(() => {
    const original = window.fetch
    window.httpErrorProbe = { cancelled: false, signal: null }
    window.fetch = (url, options) => {
      if (!String(url).includes('4.ident.me')) return original(url, options)
      httpErrorProbe.signal = options.signal
      httpErrorProbe.body = new ReadableStream({
        start(controller) { controller.enqueue(new TextEncoder().encode('service unavailable')) },
        cancel() { httpErrorProbe.cancelled = true },
      })
      return Promise.resolve(new Response(httpErrorProbe.body, { status: 503 }))
    }
  })
  await page.route('https://api-ipv4.ip.sb/**', r => r.fulfill({ body: '192.0.2.42' }))
  await button(page, 'IP').click()
  await page.getByText('192.0.2.42', { exact: true }).waitFor()
  assert.deepEqual(await page.evaluate(() => ({ aborted: httpErrorProbe.signal.aborted, cancelled: httpErrorProbe.cancelled, locked: httpErrorProbe.body.locked })), { aborted: true, cancelled: true, locked: false })
})

test('oversized detection stream is cancelled before EOF and falls back without reader leaks', async t => {
  const { page } = await fixture(t)
  await page.evaluate(() => {
    const original = window.fetch
    window.streamProbe = { cancelled: false, signal: null, body: null }
    window.fetch = (url, options) => {
      if (!String(url).includes('4.ident.me')) return original(url, options)
      const probe = window.streamProbe
      probe.signal = options.signal
      let chunk = 0
      probe.body = new ReadableStream({
        pull(controller) {
          // 86 characters but 258 bytes: trim() would otherwise accept this padding.
          if (chunk++ === 0) controller.enqueue(new TextEncoder().encode('\u3000'.repeat(86)))
          // Deliberately never close: the consumer must stop before EOF.
        },
        cancel() { probe.cancelled = true },
      })
      return Promise.resolve(new Response(probe.body))
    }
  })
  await page.route('https://api-ipv4.ip.sb/**', r => r.fulfill({ body: '192.0.2.42' }))
  await button(page, 'IP').click()
  await page.getByText('192.0.2.42', { exact: true }).waitFor()
  assert.match(await page.locator('.ip-row').first().innerText(), /IP.SB/)
  assert.deepEqual(await page.evaluate(() => ({ cancelled: streamProbe.cancelled, aborted: streamProbe.signal.aborted, locked: streamProbe.body.locked })), { cancelled: true, aborted: true, locked: false })
})

for (const mode of ['boundary', 'overflow', 'no-body', 'timeout', 'unmount', 'refresh']) {
  test(`stream detection handles ${mode} with bounded reads and released locks`, async t => {
    const { page } = await fixture(t)
    await page.evaluate(mode => {
      const original = window.fetch
      window.probes = []
      window.fetch = (url, options) => {
        if (!String(url).includes('4.ident.me')) return original(url, options)
        const probe = { signal: options.signal, cancelled: false, body: null, textCalled: false }
        window.probes.push(probe)
        if (mode === 'no-body') return Promise.resolve({ ok: true, body: null, text() { probe.textCalled = true; return Promise.resolve('192.0.2.10') } })
        // Exactly 256 UTF-8 bytes, split within a multibyte character.
        const bytes = new TextEncoder().encode('192.0.2.10' + '\u3000'.repeat(82) + (mode === 'overflow' ? ' ' : ''))
        let offset = 0
        probe.body = new ReadableStream({
          pull(controller) {
            if (['timeout', 'unmount', 'refresh'].includes(mode)) return
            if (offset === bytes.length) { if (mode !== 'overflow') controller.close(); return }
            const end = Math.min(offset + 11, bytes.length)
            controller.enqueue(bytes.slice(offset, end))
            offset = end
          },
          cancel() { probe.cancelled = true },
        })
        return Promise.resolve(new Response(probe.body))
      }
    }, mode)
    await page.route('https://api-ipv4.ip.sb/**', r => r.fulfill({ body: '192.0.2.42' }))
    if (mode === 'timeout') await page.clock.install()
    await button(page, 'IP').click()
    await page.waitForFunction(() => probes.length > 0)
    if (mode === 'timeout') await page.clock.fastForward(6001)
    if (mode === 'unmount' || mode === 'refresh') {
      await button(page, mode === 'unmount' ? '换算' : '刷新').click()
      if (mode === 'refresh') await page.waitForFunction(() => probes.length === 2)
      await page.waitForFunction(() => probes[0].cancelled && !probes[0].body.locked)
      assert.equal(await page.evaluate(() => probes[0].signal.aborted), true)
      assert.equal(await page.evaluate(() => externalOptions.some(o => o.url.includes('api-ipv4.ip.sb'))), false)
    } else {
      await page.getByText(mode === 'boundary' ? '192.0.2.10' : '192.0.2.42', { exact: true }).waitFor()
      assert.deepEqual(await page.evaluate(() => ({ locked: probes[0].body?.locked ?? false, textCalled: probes[0].textCalled })), { locked: false, textCalled: false })
      if (mode === 'overflow' || mode === 'timeout') assert.equal(await page.evaluate(() => probes[0].cancelled && probes[0].signal.aborted), true)
    }
  })
}

test('response arriving after unmount cancels its stream and releases the reader', async t => {
  const { page } = await fixture(t)
  await page.evaluate(() => {
    const original = window.fetch
    window.lateProbe = { cancelled: false }
    window.fetch = (url, options) => {
      if (!String(url).includes('4.ident.me')) return original(url, options)
      lateProbe.body = new ReadableStream({ cancel() { lateProbe.cancelled = true } })
      return new Promise(resolve => { lateProbe.resolve = () => resolve(new Response(lateProbe.body)) })
    }
  })
  await button(page, 'IP').click()
  await page.waitForFunction(() => Boolean(lateProbe.resolve))
  await button(page, '换算').click()
  await page.evaluate(() => lateProbe.resolve())
  await page.waitForFunction(() => lateProbe.cancelled && !lateProbe.body.locked, null, { timeout: 3000 })
})

test('copy and details use detected addresses; manual lookup trims input and clears failures', async t => {
  const { page } = await fixture(t)
  const lookups = []
  await page.route('**/api/ip?**', route => {
    const ip = new URL(route.request().url()).searchParams.get('address')
    lookups.push(ip)
    return route.fulfill(ip === 'bad' ? { status: 400, json: { error: '请输入有效的 IP 地址' } } : { json: result(ip) })
  })
  await button(page, 'IP').click()
  await button(page, '复制 IPv4').click()
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), '192.0.2.10')
  await button(page, '复制 IPv6').click()
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), '2001:db8::1234')
  await button(page, '查看 IPv6 详情').click()
  await query(page).getByText('测试城市', { exact: true }).waitFor()
  assert.equal(await page.getByLabel('IP 地址', { exact: true }).inputValue(), '2001:db8::1234')
  assert.deepEqual(lookups, ['2001:db8::1234'])
  assert.match(await query(page).innerText(), /数据来源：IP 归属地服务（ipwho.is）/)
  assert.match(await query(page).innerText(), /2026/)
  await page.getByLabel('IP 地址', { exact: true }).fill('   ')
  assert.equal(await button(page, '查询').isDisabled(), true)
  await page.getByLabel('IP 地址', { exact: true }).fill('  192.0.2.11  ')
  await button(page, '查询').click()
  await query(page).getByText('192.0.2.11', { exact: true }).waitFor()
  assert.equal(lookups.at(-1), '192.0.2.11')
  await page.getByLabel('IP 地址', { exact: true }).fill('bad')
  await button(page, '查询').click()
  await query(page).getByRole('alert').waitFor()
  assert.equal(await query(page).getByText('测试城市', { exact: true }).count(), 0)
  await page.getByLabel('IP 地址', { exact: true }).fill('192.0.2.12')
  await button(page, '查询').click()
  await query(page).getByText('192.0.2.12', { exact: true }).waitFor()
  assert.equal(await query(page).getByRole('alert').count(), 0)
})

test('local scope suppresses remote geography and unknown data uses a dash', async t => {
  const { page } = await fixture(t)
  await page.route('**/api/ip?**', route => route.fulfill({ json: result('10.0.0.1', { scope: 'private', source: 'local', queriedAt: 1796515200 }) }))
  await button(page, 'IP').click()
  await page.getByLabel('IP 地址', { exact: true }).fill('10.0.0.1')
  await button(page, '查询').click()
  await query(page).getByText('私有地址', { exact: true }).waitFor()
  assert.doesNotMatch(await query(page).innerText(), /测试城市|测试国家|测试网络/)
  assert.match(await query(page).innerText(), /本地地址分类/)
  assert.match(await query(page).innerText(), /不提供公网归属地/)
  assert.match(await query(page).innerText(), /2026/)
  await page.route('**/api/ip?**', route => route.fulfill({ json: { ip: '192.0.2.10', scope: 'public', type: 'IPv4', queriedAt: 'invalid' } }))
  await button(page, '查询').click()
  await query(page).getByText('192.0.2.10', { exact: true }).waitFor()
  assert.ok(await query(page).getByText('—', { exact: true }).count() >= 7)
})

test('newer lookup wins over late responses and leaving IP discards all query state', async t => {
  const { page } = await fixture(t)
  const pending = []
  await page.route('**/api/ip?**', route => pending.push(route))
  await button(page, 'IP').click()
  await page.getByLabel('IP 地址', { exact: true }).fill('192.0.2.1')
  await button(page, '查询').click()
  await query(page).getByRole('status').waitFor()
  await page.getByLabel('IP 地址', { exact: true }).fill('192.0.2.2')
  await Promise.all([page.waitForRequest(request => request.url().includes('/api/ip?address=192.0.2.2')), button(page, '查询').click()])
  assert.equal(pending.length, 2)
  await pending[1].fulfill({ json: result('192.0.2.2') })
  await query(page).getByText('192.0.2.2', { exact: true }).waitFor()
  await pending[0].fulfill({ status: 503, json: { error: '旧请求失败' } })
  await page.waitForTimeout(100)
  assert.equal(await query(page).getByRole('alert').count(), 0)
  await button(page, '查询').click()
  await query(page).getByRole('status').waitFor()
  await button(page, '换算').click()
  await pending[2].fulfill({ json: result('192.0.2.2') })
  await button(page, 'IP').click()
  assert.equal(await page.getByLabel('IP 地址', { exact: true }).inputValue(), '')
  assert.equal(await query(page).locator('dl').count(), 0)
})

test('six-second detection timeout is independent and unmount aborts outstanding detection', async t => {
  const { page } = await fixture(t)

  await page.evaluate(() => {
    window.detectSignals = []
    const original = window.fetch
    window.fetch = (url, options) => {
      if (String(url).includes('6.ident.me')) {
        window.detectSignals.push(options.signal)
        return new Promise((resolve, reject) => options.signal.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError'))))
      }
      return original(url, options)
    }
  })
  await page.clock.install()
  await button(page, 'IP').click()
  await page.getByText('192.0.2.10', { exact: true }).waitFor()
  await page.clock.fastForward(6001)
  await page.getByRole('alert').filter({ hasText: 'IPv6 暂未检测成功' }).waitFor()
  await button(page, '刷新').click()
  await page.getByRole('status').filter({ hasText: '检测中' }).first().waitFor()
  await button(page, '换算').click()
  assert.equal(await page.evaluate(() => window.detectSignals.every(signal => signal.aborted)), true)
})

for (const width of [1200, 390]) {
  test(`IP layout has no overflow at ${width}px with long IPv6 and records screenshot`, async t => {
    const { page } = await fixture(t, { width })
    await page.route('https://6.ident.me/**', route => route.fulfill({ body: '2001:db8:1234:5678:90ab:cdef:1234:5678' }))
    await page.route('**/api/ip?**', route => route.fulfill({ json: result('2001:db8:1234:5678:90ab:cdef:1234:5678', { organization: '测试组织 / Example documentation network' }) }))
    await button(page, 'IP').click()
    await button(page, '查看 IPv6 详情').click()
    await query(page).getByText('测试城市', { exact: true }).waitFor()
    await page.getByLabel('IP 地址', { exact: true }).focus()
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    assert.match(await page.locator('footer').innerText(), /第三方.*不保存查询记录.*近似/)
    if (process.env.IP_SCREENSHOT_DIR) await page.screenshot({ path: `${process.env.IP_SCREENSHOT_DIR}/tools-ip-${width}.png`, fullPage: true })
  })
}

test('IP menu opens independent private detection only on mount and explicit refresh', async t => {
  const { page, calls } = await fixture(t, { ipv6Fails: true })
  assert.equal(calls.length, 0)
  const menus = await page.getByRole('navigation', { name: '工具菜单' }).getByRole('button').allTextContents()
  assert.deepEqual(menus.slice(-2), ['换算', 'IP'])
  await button(page, 'IP').click()
  await page.getByText('192.0.2.10', { exact: true }).waitFor()
  await page.getByRole('alert').filter({ hasText: 'IPv6 暂未检测成功' }).waitFor()
  assert.doesNotMatch(await page.locator('main').innerText(), /不支持 IPv6|IPv6 不可用/)
  assert.equal(await page.locator('main h1').count(), 0)
  assert.equal(await page.locator('main h2').first().innerText(), '当前公网 IP')
  assert.equal(calls.length, 2)
  for (const options of await page.evaluate(() => window.externalOptions)) {
    assert.equal(options.credentials, 'omit')
    assert.equal(options.cache, 'no-store')
    assert.equal(options.referrerPolicy, 'no-referrer')
  }
  await button(page, '刷新').click()
  await page.getByText('192.0.2.10', { exact: true }).waitFor()
  assert.equal(calls.length, 4)
})
