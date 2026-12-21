<script setup lang="ts">
import { ref, computed, nextTick, onMounted, watch } from 'vue'
import {
  Library,
  Plus,
  Copy,
  LockKeyhole,
  Eye,
  Share2,
  Sun,
  Moon,
  Maximize,
  Minimize,
  Undo2,
  Redo2,
  Search,
  ChevronDown,
  Star,
  History,
  Download,
  Trash2,
  X,
  CloudCheck,
  RefreshCw,
  Shuffle,
  Check,
  ScanQrCode,
  Earth,
  FilePenLine,
  Ellipsis,
  ArrowRight,
  RotateCcw,
  LogOut,
  FileText,
  Clock3,
  AlertTriangle,
  PenLine,
} from 'lucide-vue-next'
import { editor, modes } from './editor'
import { api, newID, link, slugFromURL, fmt, copy, download } from './io'
import qr from 'qrcode'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
const locationHost = () => location.host
const slug = slugFromURL(),
  n = ref<any>({ slug, lang: 'text', mode: 'private', rev: 0 }),
  gate = ref('loading'),
  pwd = ref(''),
  err = ref(''),
  toast = ref(''),
  msg = ref(''),
  host = ref<HTMLElement>(),
  dialog = ref<HTMLDialogElement>(),
  panel = ref(''),
  dark = ref(localStorage.inkTheme === 'dark'),
  zen = ref(false),
  preview = ref(false),
  busy = ref(false),
  dirty = ref(false),
  syncing = ref(false),
  offline = ref(false),
  blocked = ref(false)
const content = ref(''),
  target = ref(''),
  settings = ref<any>({}),
  qrcode = ref(''),
  versions = ref<any[]>([]),
  selected = ref<any>(),
  lib = ref<any[]>([]),
  filter = ref(''),
  tab = ref('all'),
  fallback = ref(''),
  langDirty = ref(false)
const names = { private: '仅自己', read: '公开只读', edit: '公开可编辑' }
const writable = computed(
  () => !blocked.value && (n.value.owner || n.value.writable),
)
const count = computed(() => Array.from(content.value).length),
  lines = computed(() => content.value.split('\n').length)
const label = computed(() =>
  n.value.once ? '一次性领取' : names[n.value.mode],
)
const filtered = computed(() =>
  lib.value.filter(
    (i) =>
      (tab.value === 'trash'
        ? i.deleted
        : !i.deleted && (tab.value !== 'star' || i.star)) &&
      (i.slug + ' ' + i.text)
        .toLowerCase()
        .includes(filter.value.toLowerCase()),
  ),
)
const html = computed(() =>
  DOMPurify.sanitize(marked.parse(content.value, { async: false }) as string, {
    ALLOWED_TAGS: [
      'p',
      'br',
      'b',
      'strong',
      'em',
      's',
      'del',
      'blockquote',
      'pre',
      'code',
      'hr',
      'ul',
      'ol',
      'li',
      'h1',
      'h2',
      'h3',
      'h4',
      'h5',
      'h6',
      'table',
      'thead',
      'tr',
      'th',
      'td',
      'tbody',
      'a',
    ],
    ALLOWED_ATTR: [],
  }),
)
const titles = {
  share: '分享设置',
  qr: '链接与二维码',
  history: '历史版本',
  library: '我的便签',
  new: '打开或新建便签',
  more: '便签操作',
  trash: '移入回收站？',
  login: '管理登录',
  clear: '清空当前正文？',
}
let ed: ReturnType<typeof editor>,
  revChanges = 0,
  timer: any,
  toastTimer: any,
  ws: WebSocket,
  active: Promise<void> | null = null,
  revisionHint = false,
  updating = false
function theme() {
  document.documentElement.classList.toggle('dark', dark.value)
  localStorage.inkTheme = dark.value ? 'dark' : 'light'
  ed?.setDark(dark.value)
}
theme()
watch(dark, theme)
function notify(s: string) {
  toast.value = s
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => (toast.value = ''), 2400)
}
function context() {
  return { slug, id: n.value.id || '', rev: n.value.rev }
}
async function task(fn: () => Promise<any>) {
  if (busy.value) return
  busy.value = true
  err.value = ''
  try {
    await fn()
  } catch (e: any) {
    err.value = e.message || '请求失败'
  } finally {
    busy.value = false
  }
}
function hide() {
  dialog.value?.close()
  panel.value = ''
  err.value = ''
  pwd.value = ''
  settings.value = {}
  fallback.value = ''
}
function deactivate() {
  ws?.close()
  if (ed) {
    ed.destroy()
    ed = null as any
  }
  content.value = ''
  lib.value = []
  versions.value = []
  selected.value = null
  preview.value = false
}
function bind(data: any) {
  if (ed) ed.destroy()
  n.value = data
  content.value = data.text || ''
  ed = editor(
    host.value!,
    data,
    dark.value,
    (s: string) => {
      content.value = s
      changed()
    },
    () => flush(),
  )
}
async function load() {
  const data = await api('get', { slug })
  n.value = data
  gate.value = data.gate || ''
  document.title = slug + ' · 墨签'
  if (!gate.value) {
    await nextTick()
    bind(data)
    connect()
  }
}
function connect() {
  if (!n.value.id || gate.value || blocked.value || (ws && ws.readyState <= 1))
    return
  ws = new WebSocket(
    (location.protocol === 'https:' ? 'wss://' : 'ws://') +
      location.host +
      '/events?id=' +
      n.value.id,
  )
  ws.onmessage = () => {
    revisionHint = true
    refresh()
  }
  ws.onopen = () => refresh()
  ws.onclose = () => {
    if (!gate.value && !blocked.value) setTimeout(connect, 4000)
  }
}
// Every response acknowledges a particular local edit number. Typing while
// a request is in flight must leave the document dirty for the next save.
function changed() {
  revChanges++
  dirty.value = true
  msg.value = ''
  clearTimeout(timer)
  timer = setTimeout(() => flush(), 480)
}
function language(event: Event) {
  const m = (event.target as HTMLSelectElement).value
  ed.setMode(m)
  n.value.lang = m
  preview.value = false
  langDirty.value = true
  changed()
}
function abortEdit(message: string) {
  blocked.value = true
  msg.value = message
  ws?.close()
  clearTimeout(timer)
}
async function refresh() {
  if (
    !ed ||
    blocked.value ||
    gate.value ||
    updating ||
    syncing.value ||
    busy.value
  )
    return
  if (!n.value.id) return
  revisionHint = false
  updating = true
  try {
    const data = await api('get', { ...context(), wasOwner: !!n.value.owner })
    offline.value = false
    if (data.unchanged) return
    if (data.gate || data.id !== n.value.id) {
      if (dirty.value) {
        abortEdit('访问权限或地址已改变。请先复制或下载当前草稿。')
        return
      }
      hide()
      deactivate()
      n.value = data
      gate.value = data.gate || 'gone'
      return
    }
    if (
      data.rev < n.value.rev ||
      (data.rev === n.value.rev && data.owner === n.value.owner)
    )
      return
    if (!data.writable || !writable.value || data.owner !== n.value.owner) {
      if (data.owner !== n.value.owner) hide()
      if (dirty.value) {
        abortEdit('编辑权限已变更，请下载未保存的草稿。')
        return
      }
      bind(data)
      return
    }
    content.value = ed.merge(data.state)
    if (langDirty.value) data.lang = n.value.lang
    else if (data.lang !== n.value.lang) {
      ed.setMode(data.lang)
      preview.value = false
    }
    n.value = data
  } catch {
    offline.value = true
  } finally {
    updating = false
    if (dirty.value && !blocked.value && !active && !msg.value) void flush()
  }
}
async function persist() {
  clearTimeout(timer)
  while (dirty.value && !blocked.value) {
    if (updating) {
      await new Promise((r) => setTimeout(r, 50))
      continue
    }
    syncing.value = true
    const seq = revChanges
    try {
      const res = await api('save', {
        ...context(),
        text: content.value,
        state: ed.state(),
        lang: n.value.lang,
      })
      Object.assign(n.value, res, { new: false, writable: true })
      if (seq === revChanges) {
        dirty.value = false
        langDirty.value = false
      }
      offline.value = false
      msg.value = ''
      connect()
    } catch (e: any) {
      if (e.status === 409 && n.value.id) {
        syncing.value = false
        const data = await api('get', { slug })
        if (
          data.id !== n.value.id ||
          !data.writable ||
          data.owner !== n.value.owner
        ) {
          abortEdit('地址或编辑权限已变更，请先下载草稿。')
          return
        }
        content.value = ed.merge(data.state)
        if (langDirty.value) data.lang = n.value.lang
        else {
          ed.setMode(data.lang)
          preview.value = false
        }
        n.value = data
        continue
      }
      if (e.status === 409 || e.status === 403 || e.status === 410) {
        abortEdit(e.message + '。请先复制草稿再刷新。')
        return
      }
      offline.value = !e.status
      msg.value = e.status ? e.message : '连接中断，草稿暂留在本页，恢复后重试'
      return
    } finally {
      syncing.value = false
    }
  }
}
function flush() {
  if (!active)
    active = persist()
      .catch(() => {
        offline.value = true
        msg.value = '同步失败，草稿保留在本页'
      })
      .finally(() => {
        active = null
        if (revisionHint) void refresh()
      })
  return active
}
async function ensure(create = false) {
  if (create && !n.value.id && !dirty.value) {
    dirty.value = true
    revChanges++
  }
  await flush()
  if (dirty.value || blocked.value)
    throw Error('当前内容尚未同步，请先保留草稿')
}
async function login() {
  await task(async () => {
    await api(
      gate.value === 'unlock' && panel.value !== 'login' ? 'unlock' : 'login',
      { slug, password: pwd.value },
    )
    pwd.value = ''
    location.reload()
  })
}
async function reveal() {
  await task(async () => {
    const d = await api('reveal', { slug, id: n.value.id })
    content.value = d.text
    gate.value = 'revealed'
  })
}
async function copyText(s: string) {
  try {
    await copy(s)
    notify('已复制')
  } catch {
    if (panel.value) fallback.value = s
    else notify('复制受限，请手动选中正文复制')
  }
}
async function show(p: string) {
  if (panel.value) hide()
  err.value = ''
  panel.value = p
  fallback.value = ''
  target.value = ''
  pwd.value = ''
  await nextTick()
  dialog.value?.showModal()
  if (p === 'share') {
    settings.value = {
      mode: n.value.mode,
      newSlug: slug,
      password: '',
      removePassword: false,
      expires: n.value.expires || 0,
      once: n.value.once || false,
      baseRev: n.value.rev,
    }
  }
  if (p === 'library') {
    filter.value = ''
    tab.value = 'all'
    lib.value = []
  }
  if (p === 'new') return
  if (p === 'history') {
    selected.value = null
    versions.value = []
  }
  if (p === 'qr') qrcode.value = ''
  await task(async () => {
    if (p === 'library') {
      await ensure()
      lib.value = await api('list')
    }
    if (p === 'history' && n.value.id) {
      await ensure()
      versions.value = await api('history', context())
      selected.value = versions.value[0]
    }
    if (p === 'qr') {
      qrcode.value = await qr.toDataURL(link(slug), {
        width: 300,
        margin: 2,
        color: { dark: '#191830' },
      })
    }
  })
}
async function configure() {
  await task(async () => {
    const f = settings.value
    if (n.value.rev !== f.baseRev && !dirty.value)
      throw Error('其他窗口已更新便签，请关闭后重新打开分享设置')
    await ensure(true)
    const data = await api('settings', {
      ...context(),
      ...f,
      password: f.removePassword ? '' : f.password,
      expires: Number(f.expires),
    })
    Object.assign(n.value, data)
    hide()
    if (data.slug !== slug) {
      location.replace(link(data.slug))
      return
    }
    notify('分享设置已生效')
    if (data.mode !== 'private') setTimeout(() => show('qr'), 20)
  })
}
function jump(to: string) {
  task(async () => {
    if (
      !/^[\p{L}\p{N}_-][\p{L}\p{N}_.-]{0,79}$/u.test(to) ||
      [
        'api',
        'events',
        'assets',
        'logo.png',
        'healthz',
        'favicon.ico',
      ].includes(to)
    )
      throw Error(
        '请用 1–80 个汉字、字母、数字、下划线、点或短横线，不能以点开头。',
      )
    if (!gate.value) await ensure()
    location.assign(link(to))
  })
}
function star() {
  task(async () => {
    await ensure(true)
    Object.assign(
      n.value,
      await api('star', { ...context(), star: !n.value.star }),
    )
    notify(n.value.star ? '已收藏' : '已取消收藏')
  })
}
async function trash() {
  await task(async () => {
    await ensure()
    await api('trash', context())
    location.replace(link(slug))
  })
}
function restore(i: any) {
  task(async () => {
    await api('restore', { id: i.id, rev: i.rev, slug: i.slug || slug })
    location.assign(link(i.slug || slug))
  })
}
function purge(i: any) {
  if (confirm('永久删除此便签及全部历史版本？'))
    task(async () => {
      await api('purge', { slug: i.slug, id: i.id, rev: i.rev })
      lib.value = await api('list')
    })
}
function saveFile() {
  download(
    slug +
      '.' +
      ({ text: 'txt', markdown: 'md', javascript: 'js', python: 'py' }[
        n.value.lang
      ] || n.value.lang),
    content.value,
  )
}
function logout() {
  task(async () => {
    if (!blocked.value) await ensure()
    await api('logout')
    location.replace('/' + encodeURIComponent(slug))
  })
}
function versionRestore() {
  if (selected.value) {
    ed.replace(selected.value.text)
    hide()
    notify('已恢复到编辑区')
    flush()
  }
}
function clearBody() {
  ed.replace('')
  hide()
  ed.focus()
}
function expiry(v: number) {
  return v === 0 ? '永久保留' : fmt(v) + ' 到期'
}
function editFocus() {
  preview.value = false
  nextTick(() => ed.focus())
}
const times = ref<any[]>([])
watch(panel, (v) => {
  if (v === 'share') {
    const now = Math.floor(Date.now() / 1000)
    times.value = [
      [0, '永久保留'],
      [now + 600, '10 分钟'],
      [now + 3600, '1 小时'],
      [now + 86400, '1 天'],
      [now + 604800, '7 天'],
    ]
    if (n.value.expires)
      times.value.push([n.value.expires, expiry(n.value.expires)])
  }
})
onMounted(async () => {
  try {
    if (
      location.hash.startsWith('#login=') &&
      location.hostname === '127.0.0.1'
    ) {
      const pass = location.hash.slice(7)
      history.replaceState({}, '', location.pathname)
      await api('login', { password: pass })
    }
    await load()
  } catch (e: any) {
    gate.value = 'fail'
    err.value = e.message
  }
  setInterval(() => {
    if (!document.hidden) {
      if (dirty.value && offline.value) void flush()
      else void refresh()
    }
  }, 9000)
  window.addEventListener('online', () => (dirty.value ? flush() : refresh()))
  window.addEventListener('focus', refresh)
  document.addEventListener('visibilitychange', () => {
    if (document.hidden && dirty.value) void flush()
    else if (!document.hidden) void refresh()
  })
  window.addEventListener('beforeunload', (e) => {
    if (dirty.value) {
      e.preventDefault()
      e.returnValue = ''
    }
  })
  window.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && !panel.value) zen.value = false
  })
})
</script>
<template>
  <div class="app" :class="{ zen }">
    <header v-if="!zen">
      <div class="shell row">
        <div class="brand"><img src="/logo.png" alt="" />墨签</div>
        <template v-if="!gate">
          <button
            v-if="n.owner"
            class="nav"
            title="我的便签"
            @click="show('library')"
          >
            <Library /><span>我的便签</span>
          </button>
          <button
            v-if="n.owner"
            class="new"
            title="新建便签"
            @click="show('new')"
          >
            <Plus /><span>新建便签</span>
          </button>
        </template>
        <div class="grow"></div>
        <button
          class="icon"
          :title="dark ? '浅色模式' : '深色模式'"
          @click="dark = !dark"
        >
          <Sun v-if="dark" /><Moon v-else />
        </button>
        <template v-if="!gate">
          <button v-if="n.owner" class="primary" @click="show('share')">
            <Share2 />分享
          </button>
          <button v-else class="nav" @click="show('login')">管理登录</button>
        </template>
      </div>
    </header>
    <main class="shell" v-show="!gate">
      <div class="location row" v-if="!zen">
        <button
          class="path"
          title="便签地址"
          @click="n.owner ? show('new') : show('qr')"
        >
          <span class="host">{{ locationHost() }}/</span><b>{{ slug }}</b
          ><ChevronDown v-if="n.owner" />
        </button>
        <button
          class="icon small"
          title="复制当前地址"
          @click="copyText(link(slug))"
        >
          <Copy />
        </button>
        <div class="grow"></div>
        <button
          :class="['access', n.mode]"
          @click="show(n.owner ? 'share' : 'qr')"
        >
          <LockKeyhole v-if="n.mode === 'private' || n.protected" /><Earth
            v-else
          />{{ label }}
        </button>
      </div>
      <section class="paper">
        <div class="toolbar row">
          <label class="format"
            ><FileText /><select
              :value="n.lang"
              :disabled="!writable"
              aria-label="编辑格式"
              @change="language"
            >
              <option v-for="(v, k) in modes" :value="k">
                {{ v }}
              </option></select
            ><ChevronDown
          /></label>
          <button
            v-if="n.lang === 'markdown'"
            :class="{ active: preview }"
            class="previewToggle"
            title="Markdown 预览"
            @click="preview = !preview"
          >
            <Eye v-if="!preview" /><PenLine v-else /><span>{{
              preview ? '编辑' : '预览'
            }}</span>
          </button>
          <i></i>
          <template v-if="writable && !preview">
            <button class="icon undo" title="撤销" @click="ed.undo()">
              <Undo2 /></button
            ><button class="icon undo" title="重做" @click="ed.redo()">
              <Redo2 />
            </button>
          </template>
          <button
            class="icon"
            title="查找"
            @click="
              preview = false;
              nextTick(() => ed.find())
            "
          >
            <Search />
          </button>
          <div class="grow"></div>
          <button class="icon" title="复制全文" @click="copyText(content)">
            <Copy />
          </button>
          <button
            v-if="n.owner"
            :class="['icon', 'favorite', { star: n.star }]"
            title="收藏"
            @click="star"
          >
            <Star />
          </button>
          <button
            v-if="n.owner"
            class="icon hist"
            title="历史版本"
            @click="show('history')"
          >
            <History />
          </button>
          <button
            class="icon"
            :title="zen ? '退出专注' : '专注模式'"
            @click="zen = !zen"
          >
            <Minimize v-if="zen" /><Maximize v-else />
          </button>
          <button class="icon" title="更多操作" @click="show('more')">
            <Ellipsis />
          </button>
        </div>
        <div class="warning" v-if="msg">
          <AlertTriangle />{{ msg
          }}<button v-if="!blocked" @click="flush">重试</button
          ><button @click="saveFile">下载</button>
        </div>
        <div
          ref="host"
          v-show="!preview"
          :class="['edit', { plain: n.lang === 'text' }]"
          :inert="blocked"
        ></div>
        <article class="read" v-if="preview" v-html="html"></article>
        <div class="foot row">
          <span :class="['sync', { warn: msg || offline }]"
            ><RefreshCw v-if="dirty || offline" /><CloudCheck v-else />{{
              blocked
                ? '同步已暂停'
                : offline
                  ? '网络中断'
                  : syncing
                    ? '保存中'
                    : dirty
                      ? '待保存'
                      : n.new
                        ? '输入后自动保存'
                        : !writable
                          ? '只读'
                          : '已同步'
            }}</span
          >
          <span class="modified" v-if="n.updated">{{ fmt(n.updated) }}</span>
          <div class="grow"></div>
          <span>{{ count.toLocaleString() }} 字</span
          ><span>{{ lines }} 行</span>
          <button v-if="n.owner" title="有效期" @click="show('share')">
            <Clock3 />{{ expiry(n.expires || 0) }}
          </button>
        </div>
      </section>
    </main>
    <div class="gate" v-if="gate">
      <section v-if="gate === 'loading'">正在打开…</section>
      <section v-else-if="gate === 'revealed'">
        <h2>已领取</h2>
        <p>服务器已删除此便签，离开页面前请复制。</p>
        <textarea readonly :value="content"></textarea
        ><button class="primary" @click="copyText(content)">复制全文</button>
      </section>
      <section v-else-if="gate === 'once'">
        <h2>一次性便签</h2>
        <p>领取后服务器将立即删除正文和历史版本。连接中断也无法再次领取。</p>
        <button class="primary" :disabled="busy" @click="reveal">
          确认领取
        </button>
        <p class="err">{{ err }}</p>
      </section>
      <section v-else-if="gate === 'trash' || gate === 'gone'">
        <h2>
          {{
            gate === 'trash' ? '这张便签在回收站中' : '便签已失效或地址已变化'
          }}
        </h2>
        <p v-if="gate === 'trash'">移入 7 天后自动删除。恢复后仅自己可见。</p>
        <button v-if="gate === 'trash'" @click="restore(n)">恢复便签</button
        ><button @click="show('library')" class="primary">我的便签</button>
        <p class="err">{{ err }}</p>
      </section>
      <section v-else-if="gate === 'fail'">
        <h2>无法打开便签</h2>
        <p class="err">{{ err }}</p>
        <a href="/">返回首页</a>
      </section>
      <section v-else>
        <div class="mark"><LockKeyhole /></div>
        <h2>{{ gate === 'unlock' ? '输入便签密码' : '登录墨签' }}</h2>
        <p>
          {{
            gate === 'unlock'
              ? '这张便签已启用密码保护。'
              : '使用部署时设置的管理密码打开或创建私有便签。'
          }}
        </p>
        <input
          type="password"
          v-model="pwd"
          @keyup.enter="login"
          :placeholder="gate === 'unlock' ? '便签密码' : '管理密码'"
          autocomplete="current-password"
        />
        <p v-if="err" class="err">{{ err }}</p>
        <button class="primary" :disabled="busy" @click="login">
          继续<ArrowRight /></button
        ><button v-if="gate === 'unlock'" @click="show('login')">
          管理登录
        </button>
      </section>
    </div>
    <dialog ref="dialog" @cancel.prevent="hide" :class="panel">
      <div class="row title">
        <h2>{{ titles[panel] }}</h2>
        <button class="icon" aria-label="关闭" @click="hide"><X /></button>
      </div>
      <template v-if="panel === 'new'">
        <p>输入地址打开已有便签，空地址首次写入时创建。</p>
        <div class="box row">
          <span>/</span
          ><input
            autofocus
            placeholder="例如 123、工作笔记"
            v-model.trim="target"
            @keyup.enter="jump(target)"
          /><button title="随机生成地址" @click="target = newID()">
            <Shuffle />
          </button>
        </div>
        <div class="bottom">
          <button @click="target = newID()"><Shuffle />随机地址</button
          ><button
            class="primary"
            @click="jump(target)"
            :disabled="busy || !target"
          >
            打开<ArrowRight />
          </button>
        </div>
      </template>
      <template v-if="panel === 'share'">
        <label class="field">便签地址</label>
        <div class="box row">
          <span>/</span
          ><input
            aria-label="自定义地址"
            v-model.trim="settings.newSlug"
          /><button title="随机生成地址" @click="settings.newSlug = newID()">
            <Shuffle />
          </button>
        </div>
        <p v-if="settings.newSlug !== slug" class="err">
          更改地址后，旧链接将失效。
        </p>
        <label class="field">访问权限</label>
        <div class="choices">
          <button
            v-for="(name, key) in names"
            :class="{ active: settings.mode === key }"
            @click="settings.mode = key"
          >
            <LockKeyhole v-if="key === 'private'" /><Eye
              v-else-if="key === 'read'"
            /><FilePenLine v-else />{{ name }}
          </button>
        </div>
        <template v-if="settings.mode !== 'private'">
          <label class="field row"
            >访问密码（可选）<label v-if="n.protected" class="check"
              ><input
                type="checkbox"
                v-model="settings.removePassword"
              />移除密码</label
            ></label
          >
          <input
            type="password"
            v-if="!settings.removePassword"
            autocomplete="new-password"
            :placeholder="n.protected ? '留空保留原密码' : '不填即可免密访问'"
            v-model="settings.password"
          />
          <p
            v-if="
              !settings.password && (!n.protected || settings.removePassword)
            "
          >
            知道或猜到地址的人都可以{{
              settings.once
                ? '领取'
                : settings.mode === 'edit'
                  ? '查看和修改'
                  : '查看'
            }}正文。
          </p>
          <label class="check burn"
            ><input
              type="checkbox"
              v-model="settings.once"
            />一次性领取，首次领取后永久删除</label
          >
          <p v-if="settings.once">领取模式只返回一次正文，无法在线修改。</p>
        </template>
        <label class="field">有效期</label>
        <select v-model="settings.expires" aria-label="有效期">
          <option v-for="t in times" :value="t[0]">{{ t[1] }}</option>
        </select>
        <p v-if="settings.expires">到期后永久删除便签及历史版本。</p>
        <div class="bottom">
          <button @click="show('qr')" v-if="n.id"><ScanQrCode />当前链接</button
          ><button
            class="primary"
            @click="configure"
            :disabled="busy || !settings.newSlug"
          >
            <Check />保存设置
          </button>
        </div>
      </template>
      <template v-if="panel === 'qr'">
        <img class="qrCode" :src="qrcode" alt="当前网址二维码" v-if="qrcode" />
        <p class="center">
          {{ label
          }}{{ n.protected && n.mode !== 'private' ? ' · 需要密码' : '' }} ·
          {{ expiry(n.expires || 0) }}
        </p>
        <div class="box row">
          <input
            aria-label="便签链接"
            :value="link(slug)"
            readonly
            @click="($event.target as HTMLInputElement).select()"
          /><button @click="copyText(link(slug))"><Copy />复制链接</button>
        </div>
        <p>
          扫码设备需能访问此地址。{{
            n.mode === 'private' ? '仅登录管理账号后可查看。' : ''
          }}
        </p>
      </template>
      <template v-if="panel === 'login'"
        ><input
          autofocus
          type="password"
          v-model="pwd"
          @keyup.enter="login"
          placeholder="管理密码"
        />
        <div class="bottom">
          <button class="primary" @click="login">登录</button>
        </div></template
      >
      <template v-if="panel === 'more'">
        <div class="menu">
          <button @click="show('qr')" v-if="n.id">
            <ScanQrCode />链接与二维码
          </button>
          <button v-if="n.owner" @click="show('history')">
            <History />历史版本
          </button>
          <button
            v-if="n.owner"
            @click="
              hide();
              star()
            "
          >
            <Star />{{ n.star ? '取消收藏' : '收藏便签' }}
          </button>
          <button
            @click="
              saveFile();
              hide()
            "
          >
            <Download />下载正文
          </button>
          <button v-if="writable" @click="show('clear')">
            <RotateCcw />清空正文
          </button>
          <button v-if="n.owner && n.id" class="danger" @click="show('trash')">
            <Trash2 />移入回收站
          </button>
          <button v-if="n.owner || n.protected" @click="logout">
            <LogOut />退出登录
          </button>
        </div>
      </template>
      <template v-if="panel === 'clear' || panel === 'trash'"
        ><p>
          {{
            panel === 'clear'
              ? '清空后会同步到其他设备。可使用撤销恢复。'
              : '便签将停止分享，最多可在回收站保留 7 天。到期时间更早时按到期时间删除。'
          }}
        </p>
        <div class="bottom">
          <button @click="hide">取消</button
          ><button
            class="danger"
            @click="panel === 'clear' ? clearBody() : trash()"
          >
            {{ panel === 'clear' ? '确认清空' : '移入回收站' }}
          </button>
        </div></template
      >
      <template v-if="panel === 'library'">
        <div class="box row">
          <Search /><input
            autofocus
            placeholder="搜索地址或正文开头"
            v-model="filter"
          />
        </div>
        <div class="libnav row">
          <button
            v-for="(v, k) in { all: '全部', star: '收藏', trash: '回收站' }"
            :class="{ active: tab === k }"
            @click="tab = k"
          >
            {{ v }}
          </button>
          <div class="grow"></div>
          <button @click="show('new')"><Plus />新建</button>
        </div>
        <div class="items">
          <p v-if="!filtered.length" class="center">
            {{ busy ? '加载中…' : '这里还没有便签' }}
          </p>
          <div class="row item" v-for="i in filtered" :key="i.id">
            <button
              class="summary"
              :disabled="!!i.deleted"
              @click="jump(i.slug)"
            >
              <b>{{ i.star ? '★ ' : '' }}/{{ i.slug }}</b
              ><span>{{ i.text || '空白便签' }}</span
              ><small
                >{{ fmt(i.updated) }} · {{ names[i.mode]
                }}{{ i.protected ? ' · 需要密码' : '' }}</small
              >
            </button>
            <template v-if="i.deleted"
              ><button @click="restore(i)">恢复</button
              ><button title="永久删除" class="danger" @click="purge(i)">
                <Trash2 /></button
            ></template>
            <button v-else title="复制链接" @click="copyText(link(i.slug))">
              <Copy />
            </button>
          </div>
        </div>
        <div class="bottom">
          <button
            @click="
              task(async () =>
                download(
                  '墨签备份.json',
                  JSON.stringify(await api('export'), null, 2),
                ),
              )
            "
          >
            <Download />导出全部正文</button
          ><button @click="logout"><LogOut />退出</button>
        </div>
      </template>
      <template v-if="panel === 'history'">
        <p v-if="!selected">
          {{ busy ? '读取中…' : '还没有历史版本。修改正文后保留最近 30 份。' }}
        </p>
        <template v-else
          ><select v-model="selected">
            <option v-for="v in versions" :value="v">
              {{ fmt(v.updated) }} · 版本 {{ v.rev }}
            </option>
          </select>
          <pre>{{ selected.text }}</pre>
          <div class="bottom">
            <button @click="copyText(selected.text)">复制</button
            ><button class="primary" @click="versionRestore">恢复此版本</button>
          </div></template
        >
      </template>
      <p class="err" v-if="err">{{ err }}</p>
      <textarea
        v-if="fallback"
        readonly
        :value="fallback"
        @focus="($event.target as HTMLTextAreaElement).select()"
      ></textarea>
      <output v-if="toast">{{ toast }}</output>
    </dialog>
    <output v-if="toast && !panel">{{ toast }}</output>
  </div>
</template>
