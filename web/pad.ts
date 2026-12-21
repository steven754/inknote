import * as Y from 'yjs'
import { api, copy, link, slugFromURL } from './io'
import './pad.css'

const text = document.querySelector('textarea')!
const status = document.querySelector('output')!
const path = document.querySelector<HTMLButtonElement>('#path')!
const target = document.querySelector<HTMLInputElement>('#target')!
const share = document.querySelector<HTMLButtonElement>('#copy')!
const expiry = document.querySelector('#expiry')!
const slug = slugFromURL()
const doc = new Y.Doc()
const body = doc.getText('body')
let id = '',
  rev = 0,
  dirty = false,
  loading = true,
  busy = false,
  pending = false
let composing = false,
  stopped = false,
  version = 0,
  timer = 0
let ws: WebSocket
path.textContent = '/' + slug
document.title = slug + ' · 墨签'

function message(s: string, error = false) {
  status.textContent = s
  status.classList.toggle('error', error)
}
function encode() {
  const v = Y.encodeStateAsUpdate(doc)
  let s = ''
  for (let i = 0; i < v.length; i += 8192)
    s += String.fromCharCode(...v.subarray(i, i + 8192))
  return btoa(s)
}
function apply(data: any) {
  if (!data.state) return
  const update = Uint8Array.from(atob(data.state), (c) => c.charCodeAt(0))
  const test = new Y.Doc()
  try {
    Y.applyUpdate(test, update)
    const remote = test.getText('body')
    if (
      remote.toString() !== data.text ||
      !remote.toDelta().every((x: any) => typeof x.insert === 'string')
    )
      throw Error('同步数据异常')
  } finally {
    test.destroy()
  }
  const at = (i: number) =>
    Y.createRelativePositionFromTypeIndex(body, Math.min(i, body.length))
  const pos = (p: Y.RelativePosition) =>
    Y.createAbsolutePositionFromRelativePosition(p, doc)?.index || 0
  const start = at(text.selectionStart),
    end = at(text.selectionEnd)
  Y.applyUpdate(doc, update)
  if (text.value !== body.toString()) {
    const scroll = text.scrollTop
    text.value = body.toString()
    text.setSelectionRange(pos(start), pos(end))
    text.scrollTop = scroll
  }
}
function edited() {
  if (composing || text.readOnly) return
  const prev = body.toString(),
    next = text.value
  if (prev === next) return
  let i = 0,
    j = 0
  while (i < prev.length && prev[i] === next[i]) i++
  if (i && /[\uD800-\uDBFF]/.test(prev[i - 1])) i--
  while (
    j < Math.min(prev.length, next.length) - i &&
    prev[prev.length - 1 - j] === next[next.length - 1 - j]
  )
    j++
  if (j && /[\uDC00-\uDFFF]/.test(prev[prev.length - j])) j--
  doc.transact(() => {
    if (prev.length - i - j) body.delete(i, prev.length - i - j)
    if (next.length - i - j) body.insert(i, next.slice(i, next.length - j))
  })
  dirty = true
  version++
  message('待保存')
  clearTimeout(timer)
  timer = window.setTimeout(() => sync(), 350)
}
function schedule() {
  if (!stopped) void sync()
}
async function sync() {
  if (stopped) return
  if (busy || composing) {
    pending = true
    return
  }
  pending = false
  busy = true
  try {
    const seq = version,
      save = dirty
    const data = await api(save ? 'save' : 'get', {
      slug,
      id,
      rev,
      ...(save ? { text: body.toString(), state: encode() } : {}),
    })
    if (!data.unchanged) {
      if (!save) {
        if (composing) {
          pending = true
          return
        }
        apply(data)
      } else if (seq === version) dirty = false
      id = data.id
      rev = data.rev
      if (data.expires)
        expiry.setAttribute(
          'title',
          '过期时间 ' + new Date(data.expires * 1000).toLocaleString(),
        )
    }
    if (loading) {
      loading = false
      text.readOnly = false
      if (matchMedia('(pointer:fine)').matches) text.focus()
    }
    message(dirty ? '待保存' : rev > 1 ? '已同步' : '自动保存')
  } catch (e: any) {
    if (e.status === 409) {
      // Reload and merge before retrying the exact revision, including two first writers.
      try {
        const data = await api('get', { slug, id })
        if (!composing) {
          apply(data)
          id = data.id
          rev = data.rev
        }
        pending = true
      } catch {
        message('同步中断，草稿暂留本页', true)
      }
    } else if ([400, 403, 404, 410].includes(e.status)) {
      stopped = true
      ws?.close()
      text.readOnly = true
      message(e.message, true)
    } else message(e.status === 413 ? e.message : '连接中断，正在重试', true)
  } finally {
    busy = false
    if (pending && !composing && !stopped) setTimeout(schedule, 80)
  }
}
function connect() {
  if (stopped) return
  ws = new WebSocket(
    (location.protocol === 'https:' ? 'wss://' : 'ws://') +
      location.host +
      '/events?slug=' +
      encodeURIComponent(slug),
  )
  ws.onmessage = schedule
  ws.onopen = schedule
  ws.onclose = () => {
    if (!stopped) setTimeout(connect, 3000)
  }
}
text.addEventListener('input', edited)
text.addEventListener('compositionstart', () => (composing = true))
text.addEventListener('compositionend', () => {
  composing = false
  edited()
  if (pending) schedule()
})
window.addEventListener('beforeunload', (e) => {
  if (dirty || composing) {
    e.preventDefault()
    e.returnValue = ''
  }
})
document.addEventListener('visibilitychange', () => {
  if (!document.hidden || dirty) schedule()
})
window.addEventListener('online', schedule)
window.addEventListener('keydown', (e) => {
  if ((e.metaKey || e.ctrlKey) && e.key === 's') {
    e.preventDefault()
    schedule()
  }
})
share.onclick = async () => {
  try {
    await copy(link(slug))
    share.textContent = '已复制'
  } catch {
    share.textContent = '请复制网址'
  }
  setTimeout(() => (share.textContent = '复制链接'), 1400)
}
path.onclick = () => {
  target.value = slug
  path.hidden = true
  target.hidden = false
  target.focus()
  target.select()
}
target.onblur = () => {
  target.hidden = true
  path.hidden = false
}
target.onkeydown = (e) => {
  if (e.key === 'Escape') target.blur()
  if (e.key === 'Enter') {
    const next = target.value.trim()
    if (
      !/^[\p{L}\p{N}_-][\p{L}\p{N}_.-]{0,79}$/u.test(next) ||
      [
        'api',
        'events',
        'healthz',
        'assets',
        'logo.png',
        'favicon.ico',
      ].includes(next)
    ) {
      message('请输入有效地址', true)
      return
    }
    location.assign(link(next))
  }
}
setInterval(() => {
  if (!document.hidden) schedule()
}, 12000)
schedule()
connect()
