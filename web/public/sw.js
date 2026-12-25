/* CloudPan Service Worker
 * 职责：
 * 1) PWA 静态资源缓存：hashed /assets 首次访问后 cache-first；导航 network-first 并回退离线壳；
 *    /icons、字体与静态图片 stale-while-revalidate；/api、/dav、/share-target 与上传下载请求一律直通，
 *    绝不把用户文件内容写入公共静态缓存。
 * 2) Web Share Target：POST /share-target → 文件/文本/链接暂存 IndexedDB 后跳回桌面。
 * 3) Web Push：push 通知与点击聚焦。
 * 4) 更新策略：新 SW 安装后进入 waiting，不自动接管；用户确认后经 SKIP_WAITING 切换再刷新，
 *    避免正在编辑云幕/Office 的页面被自动刷新丢草稿。
 */
'use strict'

const SW_VERSION = '__CP_SW_VERSION__'
const CACHE = 'cp-static-' + SW_VERSION
const PRECACHE = ['/', '/index.html', '/manifest.json', '/icons/pwa/icon-192.png', '/icons/pwa/icon-512.png', '/icons/pwa/maskable-512.png']
const MAX_RUNTIME_ENTRIES = 260
const DB_NAME = 'cp_share'
const STORE = 'queue'

self.addEventListener('install', (event) => {
  event.waitUntil((async () => {
    const cache = await caches.open(CACHE)
    await Promise.allSettled(PRECACHE.map(async (url) => {
      const res = await fetch(url, { cache: 'reload' })
      if (res && res.ok) await cache.put(url, res)
    }))
  })())
})

self.addEventListener('activate', (event) => {
  event.waitUntil((async () => {
    const keys = await caches.keys()
    await Promise.all(keys.filter(k => k.startsWith('cp-static-') && k !== CACHE).map(k => caches.delete(k)))
    await self.clients.claim()
  })())
})

self.addEventListener('message', (event) => {
  if (event.data && event.data.type === 'SKIP_WAITING') self.skipWaiting()
  if (event.data && event.data.type === 'GET_VERSION') {
    event.source?.postMessage?.({ type: 'CP_SW_VERSION', version: SW_VERSION })
  }
})

function isBypass(url) {
  const p = url.pathname
  return p === '/sw.js' || p.startsWith('/api/') || p === '/api' || p.startsWith('/dav') || p === '/share-target'
    || p.startsWith('/downloads/') || p.startsWith('/uploads/')
}

function isCacheableAsset(url, request) {
  const p = url.pathname
  if (p.startsWith('/assets/')) return true
  if (p.startsWith('/icons/') || p.startsWith('/fonts/') || p.startsWith('/wallpapers/')) return true
  if (p === '/manifest.json') return true
  const d = request.destination
  return d === 'style' || d === 'script' || d === 'font' || d === 'image'
}

async function trimCache(cache) {
  try {
    const keys = await cache.keys()
    if (keys.length <= MAX_RUNTIME_ENTRIES) return
    // 保留预缓存壳，裁剪最旧的运行时资源
    const runtime = keys.filter(r => !PRECACHE.includes(new URL(r.url).pathname))
    const drop = runtime.slice(0, Math.max(0, keys.length - MAX_RUNTIME_ENTRIES))
    await Promise.all(drop.map(r => cache.delete(r)))
  } catch { /* 忽略配额裁剪失败 */ }
}

async function cacheFirst(request) {
  const cache = await caches.open(CACHE)
  const hit = await cache.match(request)
  if (hit) return hit
  const res = await fetch(request)
  if (res && res.ok) { cache.put(request, res.clone()).then(() => trimCache(cache)).catch(() => {}) }
  return res
}

async function staleWhileRevalidate(request) {
  const cache = await caches.open(CACHE)
  const hit = await cache.match(request)
  const network = fetch(request).then((res) => {
    if (res && res.ok) { cache.put(request, res.clone()).then(() => trimCache(cache)).catch(() => {}) }
    return res
  }).catch(() => null)
  return hit || (await network) || Response.error()
}

async function navigationNetworkFirst(request) {
  const cache = await caches.open(CACHE)
  try {
    const res = await fetch(request)
    if (res && res.ok) cache.put('/index.html', res.clone()).catch(() => {})
    return res
  } catch {
    const cached = await cache.match('/index.html') || await cache.match('/')
    return cached || new Response('CloudPan 当前离线，且尚未缓存界面资源。请恢复网络后重试。', {
      status: 503, headers: { 'Content-Type': 'text/plain; charset=utf-8' }
    })
  }
}

self.addEventListener('fetch', (event) => {
  const req = event.request
  const url = new URL(req.url)
  if (req.method === 'POST' && url.pathname === '/share-target') {
    event.respondWith(handleShare(req))
    return
  }
  if (req.method !== 'GET') return
  if (url.origin !== self.location.origin) return
  if (isBypass(url)) return
  if (req.headers.get('range')) return

  if (req.mode === 'navigate') {
    event.respondWith(navigationNetworkFirst(req))
    return
  }
  if (url.pathname.startsWith('/assets/')) {
    event.respondWith(cacheFirst(req))
    return
  }
  if (isCacheableAsset(url, req)) {
    event.respondWith(staleWhileRevalidate(req))
  }
})

function openDB() {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, 1)
    req.onupgradeneeded = () => { req.result.createObjectStore(STORE, { keyPath: 'at' }) }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })
}

async function handleShare(req) {
  let fd
  try {
    fd = await req.formData()
  } catch {
    return Response.redirect(new URL('/#/desktop?share=bad', self.location).href, 303)
  }
  const entry = { at: Date.now(), files: [], text: String(fd.get('text') || ''), url: String(fd.get('url') || '') }
  for (const [, v] of fd.entries()) {
    if (v instanceof File) entry.files.push({ name: v.name || 'shared', type: v.type || '', blob: v })
  }
  if (!entry.files.length && !entry.text && !entry.url) {
    return Response.redirect(new URL('/#/desktop?share=bad', self.location).href, 303)
  }
  const db = await openDB()
  await new Promise((resolve, reject) => {
    const tx = db.transaction(STORE, 'readwrite')
    tx.objectStore(STORE).add(entry)
    tx.oncomplete = resolve
    tx.onerror = () => reject(tx.error)
  })
  db.close()
  return Response.redirect(new URL('/#/desktop?share=' + entry.at, self.location).href, 303)
}

self.addEventListener('push', (e) => {
  let d = {}
  try { d = e.data ? e.data.json() : {} } catch { /* 非 JSON 载荷退回空 */ }
  const title = d.title || 'CloudPan 通知'
  e.waitUntil(self.registration.showNotification(title, {
    body: d.body || '',
    tag: d.tag || 'cloudpan',
    icon: '/icons/pwa/icon-192.png',
    badge: '/icons/pwa/icon-192.png',
    data: { notify: true }
  }))
})

self.addEventListener('notificationclick', (e) => {
  e.notification.close()
  e.waitUntil((async () => {
    const cs = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
    for (const c of cs) {
      await c.focus()
      c.postMessage({ type: 'cp-notify-open' })
      return
    }
    await self.clients.openWindow('/#/desktop')
  })())
})

// 订阅轮换（pushsubscriptionchange）：SW 内无登录凭据，不做 DELETE；
// 应用端（SettingsApp/启动补订阅）会 PUT 覆盖同端点，服务端对 410 自动清理失效订阅。
