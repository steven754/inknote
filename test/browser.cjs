const { chromium, webkit } = require('playwright-core')
const assert = require('node:assert/strict')
const cp = require('node:child_process'),
  fs = require('node:fs'),
  os = require('node:os'),
  path = require('node:path')
;(async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'inknote-test-'))
  const srv = cp.spawn(process.env.INKNOTE_BIN || './inknote', ['-preview'], {
    env: { ...process.env, INKNOTE_DATA: dir },
    stdio: ['ignore', 'pipe', 'inherit'],
  })
  let browser
  try {
    const url = await new Promise((resolve, reject) => {
      let x = ''
      srv.stdout.on('data', (d) => {
        x += d
        const match = x.match(/http:\S+login=\w{48}/)
        if (match) resolve(match[0])
      })
      srv.on('exit', () => reject(Error('start failed')))
    })
    const origin = new URL(url).origin
    const engine = process.env.WEBKIT ? webkit : chromium
    browser = await engine.launch(
      process.env.WEBKIT
        ? { executablePath: process.env.WEBKIT_PATH }
        : { channel: 'chrome' },
    )
    const errs = []
    async function page(width, height) {
      const p = await browser.newPage({ viewport: { width, height } })
      p.setDefaultTimeout(6500)
      p.on('pageerror', (e) => {
        console.error(e)
        errs.push(e.message)
      })
      p.on('console', (e) => {
        if (e.type() === 'error') console.error(e.text().slice(0, 200))
      })
      return p
    }
    const a = await page(1240, 760),
      b = await page(390, 844)
    const btn = (p, s) => p.getByRole('button', { name: s, exact: true })
    const ed = (p) => p.locator('.cm-content')
    const waitSync = async (p) =>
      p.locator('.sync').filter({ hasText: '已同步' }).waitFor()
    const get = (p, txt) => p.getByText(txt, { exact: true }).first()
    const capture = async (p, name) => {
      if (process.env.SHOTS)
        await p.screenshot({
          path: path.join(process.env.SHOTS, name + '.png'),
        })
    }
    await a.goto(url)
    await ed(a).waitFor()
    await btn(a,'新建便签').click()
    await a.locator('dialog input').fill('123')
    await btn(a,'打开').click()
    await a.waitForURL(origin+'/123')
    await ed(a).click()
    await a.keyboard.insertText(
      '墨签 · 周末出行计划\n\n周六 09:30  在图书馆门口集合\n骑行路线：沿江绿道 → 滨河公园 → 老街\n\n随身清单\n☑ 相机和备用电池\n☐ 野餐垫、水果、咖啡\n☐ 记得带上雨伞',
    )
    await waitSync(a)
    await a.locator('[title="收藏"]').click()
    await a.locator('button.star').waitFor()
    await btn(a,'我的便签').click()
    await a.locator('dialog .summary').waitFor()
    await btn(a,'收藏').last().click()
    assert.match(await a.locator('dialog .summary').innerText(),/123/)
    await a.locator('dialog .title button').click()
    await b.goto(origin + '/123')
    await get(b, '登录墨签').waitFor()
    await capture(a, 'desktop')
    await btn(a, '分享').click()
    await btn(a, '公开可编辑').click()
    await capture(a, 'sharing')
    await btn(a, '保存设置').click()
    await a.locator('.qrCode').waitFor()
    await a.locator('#app dialog .title button').click()
    await b.reload()
    await ed(b).waitFor()
    assert.match(await ed(b).innerText(), /周末/)
    await capture(b, 'mobile')
    assert.ok(
      await b.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    )
    await Promise.all(
      [a, b].map(async (p, i) => {
        await ed(p).focus()
        await p.keyboard.press('Control+End')
        await p.keyboard.insertText(i ? '手机端' : '电脑端')
      }),
    )
    await Promise.all(
      [a, b].map((p) =>
        p.waitForFunction(() =>
          ['手机端', '电脑端'].every((s) =>
            document.querySelector('.cm-content').textContent.includes(s),
          ),
        ),
      ),
    )
    assert.equal(await ed(a).innerText(), await ed(b).innerText())
    console.log('private, public custom edit, concurrent merge OK')
    await a.locator('[aria-label="编辑格式"]').selectOption('markdown')
    await waitSync(a)
    await a.locator('[title="Markdown 预览"]').click()
    await a.locator('article').waitFor()
    await a.locator('[title="Markdown 预览"]').click()
    await a.locator('[title="历史版本"]').click()
    await a.locator('dialog pre').waitFor()
    await btn(a, '恢复此版本').click()
    await waitSync(a)
    await btn(a, '分享').click()
    await btn(a, '公开只读').click()
    await a.locator('dialog input[type=password]').fill('guest42')
    await a.locator('dialog input[aria-label="自定义地址"]').fill('便签')
    await btn(a, '保存设置').click()
    await a.waitForURL(origin + '/' + encodeURIComponent('便签'))
    await b.goto(origin + '/' + encodeURIComponent('便签'))
    await get(b, '输入便签密码').waitFor()
    await b.locator('input[type=password]').fill('guest42')
    await btn(b, '继续').click()
    await ed(b).waitFor()
    assert.equal(await ed(b).getAttribute('contenteditable'), 'false')
    console.log('password, history, markdown, rename, read-only OK')
    await btn(a, '分享').click()
    await get(a, '移除密码').click()
    await get(a, '一次性领取，首次领取后永久删除').click()
    await btn(a, '保存设置').click()
    await a.locator('.qrCode').waitFor()
    await b.reload()
    await btn(b, '确认领取').click()
    await get(b, '已领取').waitFor()
    await b.reload()
    await get(b, '登录墨签').waitFor()
    console.log('one-time pickup OK')
    assert.deepEqual(errs, [])
  } finally {
    await browser?.close()
    srv.kill()
    fs.rmSync(dir, { recursive: true, force: true })
  }
})().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
