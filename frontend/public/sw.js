// 3RDVN HUB installed app (PWA). Owner, 2026-10-08: the app showed a black screen for ~5 s, then waited again,
// because every launch fetched the page and its scripts through Cloudflare first. Now:
// - the app shell (the one HTML page of this single-page app) opens from the phone at once and is refreshed in the
//   background, so the next launch has the newest one;
// - script / style files under /_nuxt/ (names change on every build, old ones stay on the server) come from the
//   phone after their first download;
// - everything else (API, tracking links /t/, images, eKYC) always goes to the network, untouched.
const SHELL = "hub-shell-v1"
const ASSETS = "hub-assets-v1"
const SHELL_KEY = "/__shell"

self.addEventListener("install", (event) => {
  self.skipWaiting()
  event.waitUntil(
    caches.open(SHELL).then((c) =>
      fetch("/dashboard", { credentials: "same-origin", cache: "no-store" })
        .then((res) => (res.ok ? c.put(SHELL_KEY, res) : undefined))
        .catch(() => {}),
    ),
  )
})

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== SHELL && k !== ASSETS).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  )
})

function isAppPage(url) {
  if (url.origin !== self.location.origin) return false
  const p = url.pathname
  if (p.startsWith("/api/") || p.startsWith("/t/") || p.startsWith("/_nuxt/") || p.startsWith("/ekyc") || p.startsWith("/phat-hanh")) return false
  // A file (sitemap.xml, robots.txt, images…) is not an app page.
  return !/\.[a-z0-9]+$/i.test(p)
}

async function refreshShell(request) {
  try {
    const res = await fetch(request, { cache: "no-store" })
    const type = res.headers.get("content-type") || ""
    if (res.ok && !res.redirected && type.includes("text/html")) {
      const c = await caches.open(SHELL)
      await c.put(SHELL_KEY, res.clone())
    }
    return res
  } catch (err) {
    return undefined
  }
}

self.addEventListener("fetch", (event) => {
  const req = event.request
  if (req.method !== "GET") return
  const url = new URL(req.url)

  if (req.mode === "navigate" && isAppPage(url)) {
    event.respondWith(
      (async () => {
        const cached = await caches.match(SHELL_KEY)
        const fresh = refreshShell(req)
        if (cached) {
          event.waitUntil(fresh)
          return cached
        }
        return (await fresh) || fetch(req)
      })(),
    )
    return
  }

  if (url.origin === self.location.origin && url.pathname.startsWith("/_nuxt/") && !url.pathname.startsWith("/_nuxt/builds/")) {
    event.respondWith(
      (async () => {
        const c = await caches.open(ASSETS)
        const hit = await c.match(req)
        if (hit) return hit
        const res = await fetch(req)
        if (res.ok) {
          await c.put(req, res.clone())
          // Old builds pile up: keep the newest 600 files.
          const keys = await c.keys()
          if (keys.length > 600) await Promise.all(keys.slice(0, keys.length - 600).map((k) => c.delete(k)))
        }
        return res
      })(),
    )
  }
})

// Phone notifications (owner, 2026-10-08). The server sends {title, body, link, tag, unread}; the phone shows it,
// puts the unread number on the app icon, and a tap opens the page it is about (in the open app, or starts it).
self.addEventListener("push", (event) => {
  let msg = {}
  try {
    msg = event.data ? event.data.json() : {}
  } catch (err) {
    msg = { body: event.data ? event.data.text() : "" }
  }
  const title = msg.title || "3RDVN HUB"
  const show = self.registration.showNotification(title, {
    body: msg.body || "",
    icon: "/api/v1/pwa/icon-192.png",
    badge: "/api/v1/pwa/icon-192.png",
    tag: msg.id || msg.tag || undefined,
    // Like an app (owner, 2026-10-26): the phone's own notification sound and buzz every time, never a sound file.
    renotify: Boolean(msg.id || msg.tag),
    silent: false,
    vibrate: [90, 50, 90],
    timestamp: Date.now(),
    data: { link: msg.link || "/notifications" },
  })
  const badge = typeof msg.unread === "number" && self.navigator.setAppBadge
    ? (msg.unread > 0 ? self.navigator.setAppBadge(msg.unread) : self.navigator.clearAppBadge()).catch(() => {})
    : Promise.resolve()
  event.waitUntil(Promise.all([show, badge]))
})

self.addEventListener("notificationclick", (event) => {
  event.notification.close()
  const link = (event.notification.data && event.notification.data.link) || "/notifications"
  const target = new URL(link, self.location.origin).href
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((wins) => {
      for (const w of wins) {
        if (new URL(w.url).origin === self.location.origin) {
          return w.focus().then((c) => (c && "navigate" in c ? c.navigate(target) : undefined)).catch(() => self.clients.openWindow(target))
        }
      }
      return self.clients.openWindow(target)
    }),
  )
})
