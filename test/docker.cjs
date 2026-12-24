// Run from the repo root with the target image already loaded into local Docker.
const { execFileSync } = require('node:child_process')
const { randomBytes } = require('node:crypto')
const assert = require('node:assert/strict')
const Y = require('yjs')

const project = 'inknote-test-' + randomBytes(8).toString('hex')
const env = { ...process.env, INKNOTE_BIND: '127.0.0.1', INKNOTE_PORT: '0' }
function compose(...args) {
  return execFileSync(
    'docker',
    ['compose', '-f', 'compose.yaml', '-p', project, ...args],
    { env, encoding: 'utf8', stdio: ['ignore', 'pipe', 'inherit'] },
  ).trim()
}
function up() {
  compose('up', '-d', '--pull', 'never', '--wait', '--wait-timeout', '60')
  const address = compose('port', 'inknote', '18736')
  assert.match(address, /^127\.0\.0\.1:\d+$/)
  return 'http://' + address
}
async function test() {
  const target = env.INKNOTE_IMAGE
  if (env.INKNOTE_UPGRADE_FROM) env.INKNOTE_IMAGE = env.INKNOTE_UPGRADE_FROM
  let base = up()
  const home = await fetch(base, { redirect: 'manual' })
  assert.equal(home.status, 302)
  const path = home.headers.get('location')
  assert.match(path, /^\/[a-z]{4}$/)
  async function api(op, fields) {
    const res = await fetch(base + '/api', {
      method: 'POST',
      headers: { 'X-InkNote': '1', 'Content-Type': 'application/json' },
      body: JSON.stringify({ op, slug: path.slice(1), ...fields }),
    })
    assert.equal(res.status, 200)
    return res.json()
  }
  const { id, rev } = await api('get')
  const text = '{"墨签":"Docker"}'
  const doc = new Y.Doc()
  doc.getText('body').insert(0, text)
  const state = Buffer.from(Y.encodeStateAsUpdate(doc)).toString('base64')
  const saved = await api('save', { id, rev, text, state, lang: 'json' })
  compose('down')
  if (target) env.INKNOTE_IMAGE = target
  else delete env.INKNOTE_IMAGE
  base = up()
  const restored = await api('get')
  assert.deepEqual(restored, { ...saved, text, state })
  console.log('PASS: healthy, anonymous, random address, edit and recreate with persistent data')
}
test().catch((error) => {
  console.error(error)
  process.exitCode = 1
}).finally(() => compose('down', '--volumes'))
