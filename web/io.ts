export async function api(op: string, params: any = {}) {
  const res = await fetch('/api', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-InkNote': '1' },
    body: JSON.stringify({ ...params, op }),
    signal: AbortSignal.timeout(20000),
  })
  const data = await res.json()
  if (!res.ok)
    throw Object.assign(Error(data.error || '请求失败'), { status: res.status })
  return data
}
export const link = (slug: string) =>
  location.origin + '/' + encodeURIComponent(slug)
export function slugFromURL() {
  try {
    return decodeURIComponent(location.pathname.slice(1)) || 'home'
  } catch {
    return ''
  }
}
export function newID() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
    b.toString(16).padStart(2, '0'),
  ).join('')
}
export const fmt = (n: number) =>
  new Date(n * 1000).toLocaleString('zh-CN', {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
export function download(name: string, text: string) {
  const url = URL.createObjectURL(
    new Blob([text], { type: 'text/plain;charset=utf-8' }),
  )
  const a = document.createElement('a')
  a.download = name
  a.href = url
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 30000)
}
export async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    const area = document.createElement('textarea')
    area.value = text
    ;(document.querySelector('dialog[open]') || document.body).appendChild(area)
    area.select()
    try {
      if (!document.execCommand('copy')) throw Error('请手动复制')
    } finally {
      area.remove()
    }
  }
}
