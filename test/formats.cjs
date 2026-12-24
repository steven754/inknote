const { chromium, webkit } = require(process.env.WEBKIT_RUNTIME || 'playwright-core')
const assert = require('node:assert/strict')
const url = process.env.INKNOTE_TEST_URL || 'http://127.0.0.1:18986'
;(async () => {
  const b = process.env.WEBKIT
    ? await webkit.launch({ executablePath: process.env.WEBKIT_PATH, headless: true })
    : await chromium.launch({ channel: 'chrome', headless: true })
  const errors = []
  try {
    const a = await b.newPage({ viewport: { width: 1200, height: 740 } })
    const p = await b.newPage({
      viewport: { width: 360, height: 760 },
      colorScheme: 'dark',
    })
    for (const page of [a, p]) {
      page.setDefaultTimeout(13000)
      page.on('pageerror', (e) => errors.push(e.message))
      page.on('console', (msg) => {
        if (msg.type() === 'error' && !msg.text().includes('409'))
          console.log(msg.text().slice(0, 100))
      })
    }
    const plain = (page) => page.locator('textarea:not([readonly])')
    const code = (page) => page.locator('#code .cm-content')
    const waitMode = (page, lang) =>
      page.waitForFunction(
        (l) =>
          document.querySelector('#format').dataset.language === l &&
          !document.querySelector(l === 'text' ? 'textarea' : '#code').hidden,
        lang,
      )
    const saved = () =>
      a.locator('output').filter({ hasText: '已同步' }).waitFor()
    const paste = (page, source, rich = '') =>
      plain(page).evaluate(
        (el, [source, rich]) => {
          const clipboardData = new DataTransfer()
          clipboardData.setData('text/plain', source)
          if (rich) clipboardData.setData('text/html', rich)
          el.dispatchEvent(
            new ClipboardEvent('paste', {
              bubbles: true,
              cancelable: true,
              clipboardData,
            }),
          )
        },
        [source, rich],
      )
    await a.goto(url + '/')
    await plain(a).waitFor()
    const note = a.url()
    assert.match(new URL(note).pathname, /^\/[a-z]{4}$/)
    assert.equal(await plain(a).inputValue(), '')
    await p.goto(note)
    await plain(p).waitFor()
    await plain(a).fill('services:\n  web:\n    image: nginx')
    await waitMode(a, 'yaml')
    await waitMode(p, 'yaml')
    await a.selectOption('#format', 'text')
    await waitMode(p, 'text')
    await plain(a).fill('SELECT * FROM example')
    await saved()
    await a.reload()
    await plain(a).waitFor()
    assert.equal(await a.locator('#format').inputValue(), 'text')
    await a.selectOption('#format', 'auto')
    await waitMode(a, 'sql')
    await waitMode(p, 'sql')
    assert.equal(await p.locator('#format').inputValue(), 'auto')
    await code(a).click()
    await a.keyboard.press('Meta+a')
    await a.keyboard.insertText('def greet():\n    print("hello")')
    await waitMode(a, 'python')
    await waitMode(p, 'python')
    await a.keyboard.press('Meta+a')
    await a.keyboard.press('Backspace')
    await waitMode(a, 'text')
    await waitMode(p, 'text')
    console.log('Auto YAML, plain override persists, SQL, Python, clear OK')
    await paste(a, '{"id":9223372036854775807,"items":[true,"A B"],"ok":{}}')
    await waitMode(a, 'json')
    await a.locator('#action').click()
    await saved()
    await waitMode(p, 'json')
    await p
      .locator('.cm-line')
      .filter({ hasText: '9223372036854775807,' })
      .waitFor()
    assert((await p.locator('.cm-line').count()) > 3)
    assert((await a.locator('.cm-line span').count()) > 2)
    assert(await p.locator('.cm-lineNumbers').isVisible())
    await p.reload()
    await waitMode(p, 'json')
    await code(p).waitFor()
    await code(p).click()
    await p.keyboard.press('Meta+End')
    await p.keyboard.insertText('修改测试')
    await code(a).filter({ hasText: '修改测试' }).waitFor()
    console.log(
      'JSON highlighting + format + large integer + reload + two-way editing OK',
    )
    for (const lang of [
      'yaml',
      'sql',
      'typescript',
      'python',
      'javascript',
      'html',
      'css',
    ]) {
      await a.selectOption('#format', lang)
      await waitMode(a, lang)
      await code(a).waitFor()
    }
    await a.selectOption('#format', 'text')
    await plain(a).waitFor()
    assert((await plain(a).inputValue()).includes('修改测试'))
    await plain(a).fill('')
    await saved()
    await waitMode(p, 'text')
    await a.selectOption('#format', 'auto')
    await saved()
    await a.reload()
    await plain(a).waitFor()
    await paste(
      a,
      '测试笔记',
      '<h2>测试笔记</h2><ul><li><b>粗体</b></li></ul><table><tr><td>名字</td><td>数量</td></tr><tr><td>苹果</td><td>2</td></tr></table><img src="https://example.invalid/a.png" onerror="alert(1)">',
    )
    await waitMode(a, 'markdown')
    await a.locator('#action').click()
    await a.locator('#preview h2').waitFor()
    await a.locator('#preview li strong').waitFor()
    await a.locator('#preview td').filter({ hasText: '苹果' }).waitFor()
    assert.equal(await a.locator('#preview img, #preview script').count(), 0)
    await waitMode(p, 'markdown')
    await p.locator('#action').click()
    await p.locator('#preview table').waitFor()
    assert(
      await p.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    )
    if (process.env.SHOTS) {
      await p.screenshot({ path: process.env.SHOTS + '/mobile.png' })
      await a.locator('#action').click()
      await a.screenshot({ path: process.env.SHOTS + '/desktop.png' })
    }
    await a.selectOption('#format', 'text')
    await plain(a).fill('')
    await saved()
    await p.reload()
    await plain(p).waitFor()
    assert.equal(await plain(p).inputValue(), '')
    assert.deepEqual(errors, [])
    console.log(
      'Language changes, rich paste, Markdown tables/preview, mobile width, clear OK',
    )
  } finally {
    await b.close()
  }
})().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
