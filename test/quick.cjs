const { chromium, webkit } = require(process.env.WEBKIT_RUNTIME || 'playwright-core')
const assert = require('node:assert/strict')
const url = process.env.INKNOTE_TEST_URL || 'http://127.0.0.1:18986'
const local = url === 'http://127.0.0.1:18986'
;(async () => {
  const b = process.env.WEBKIT
    ? await webkit.launch({ executablePath: process.env.WEBKIT_PATH, headless: true })
    : await chromium.launch({ channel: 'chrome', headless: true })
  try {
    const a = await b.newPage({ viewport: { width: 1200, height: 740 } })
    const peer = await b.newPage({ viewport: { width: 390, height: 844 } })
    const errs = []
    for (const p of [a, peer]) {
      p.on('pageerror', (e) => errs.push(e.message))
      p.setDefaultTimeout(11000)
    }
    const field = (p) => p.locator('textarea:not([readonly])')
    const open = async (p, link) => {
      await p.goto(link)
      await field(p).waitFor()
      // The WebSocket opening triggers a second sync. Let it finish before navigating again.
      await p.waitForLoadState('networkidle')
      assert.equal(await p.locator('input[type=password]').count(), 0)
      assert.equal(await p.getByText('管理登录').count(), 0)
    }
    const same = async (p, txt) =>
      p.waitForFunction(
        (s) => document.querySelector('textarea').value === s,
        txt,
      )
    await open(a, url + '/')
    const link = a.url()
    assert.match(new URL(link).pathname, /^\/[a-z]{4}$/)
    await a.getByRole('link', { name: '新建便签' }).click()
    await a.waitForURL((u) => u.href !== link)
    await field(a).waitFor()
    assert.match(new URL(a.url()).pathname, /^\/[a-z]{4}$/)
    const addr = link
    await open(a, addr)
    await open(peer, addr)
    assert.equal(await field(a).inputValue(), '')
    let events = 0
    peer.on('websocket', (ws) => ws.on('framereceived', () => events++))
    await open(peer, addr)
    const txt = '墨签同步测试🍃'
    await field(a).fill(txt)
    await same(peer, txt)
    await field(peer).fill('另一端回复😀')
    await same(a, '另一端回复😀')
    await open(a, addr)
    assert.equal(await field(a).inputValue(), '另一端回复😀')
    await Promise.all([field(a).press('End'), field(peer).press('End')])
    await Promise.all([
      a.keyboard.insertText('A'),
      peer.keyboard.insertText('B'),
    ])
    for (const p of [a, peer])
      await p.waitForFunction(() =>
        /回复😀(AB|BA)$/.test(document.querySelector('textarea').value),
      )
    assert.equal(await field(a).inputValue(), await field(peer).inputValue())
    assert(events > 0)
    await field(a).fill('')
    await same(peer, '')
    await a.locator('output').filter({ hasText: '已同步' }).waitFor()
    await open(peer, addr)
    assert.equal(await field(peer).inputValue(), '')
    if (local) {
      await a.locator('#path').click()
      await a.locator('#target').fill('中文123')
      await a.locator('#target').press('Enter')
      await a.waitForURL(
        (u) => u.href !== link && /^\/[a-z]{4}$/.test(u.pathname),
      )
      await field(a).waitFor()
    }
    for (const bad of ['1234', 'dh3l', '!2dd', 'AbCd']) {
      await open(a, url + '/' + bad)
      assert.match(new URL(a.url()).pathname, /^\/[a-z]{4}$/)
      assert.equal(await field(a).inputValue(), '')
    }
    assert.deepEqual(errs, [])
    console.log(
      'PASS: random, direct blank, two-way, WebSocket, reload, concurrent edits, clear, no password',
    )
  } finally {
    await b.close()
  }
})().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
