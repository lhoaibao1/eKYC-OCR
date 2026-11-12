// Thẻ chia sẻ link (owner, 2026-10-27): the app is a SPA, so Zalo / Facebook / Messenger only see the HTML this server
// sends. Every page's HTML gets the title, description and picture for its own address — the owner's setting for
// that link, a campaign's name / commission / banner, else the site default (backend/server/share_meta.go) — in
// place of the fixed tags in nuxt.config.ts. If the API does not answer quickly, the fixed tags stay.
const api = process.env.HUB_API || (process.env.PORT === "3421" ? "http://127.0.0.1:3411" : "http://127.0.0.1:3410")

const fixed = [
  /<title>[\s\S]*?<\/title>/g,
  /<meta[^>]+name="description"[^>]*>/g,
  /<meta[^>]+property="og:(?:url|title|description|image(?::[a-z_]+)?)"[^>]*>/g,
  /<meta[^>]+name="twitter:(?:title|description|image)"[^>]*>/g,
]
const esc = (v: string) => v.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;")

// UAT's installed app is told apart from Prod's by its name (backend/server/pwa_uat.go does the icon).
const uat = process.env.HUB_ENV === "uat" || process.env.PORT === "3421"

type Look = { product_name?: string; favicon_url?: string; app?: { icon_url?: string; short_name?: string } }
// A short hash of a setting, so a changed favicon / icon / name gets a new address and browsers fetch it again
// (owner, 2026-10-27: "favicon sửa 7 kiếp nó vẫn là như cũ").
const tag = (v: string) => { let h = 5381; for (const c of v) h = ((h * 33) ^ c.charCodeAt(0)) >>> 0; return h.toString(36) }
const json = async <T>(url: string) => {
  try {
    const res = await fetch(url, { signal: AbortSignal.timeout(1500) })
    return res.ok ? ((await res.json()) as { data?: T }).data : undefined
  } catch {
    return undefined
  }
}

// Cài đặt → Thương hiệu / Ứng dụng điện thoại decide the tab icon, the home-screen name and icon (owner, 2026-10-27:
// "cài đặt logo hay favicon … app nó y chang, cả tên ứng dụng"): the fixed tags of nuxt.config.ts are swapped for the
// configured ones, with versioned addresses.
function brand(html: { head: string[] }, look: Look) {
  const name = look.product_name || "3RDHub Vietnam"
  let short = look.app?.short_name || name.slice(0, 12)
  if (uat) short = `${short.slice(0, 8)} UAT`
  const fav = tag(look.favicon_url || "default")
  const icon = tag(look.app?.icon_url || "default")
  const manifest = tag(`${name}|${short}|${look.app?.icon_url || ""}${uat ? "|uat" : ""}`)
  const icon2 = uat ? `${icon}u` : icon
  html.head = html.head.map((chunk) => chunk
    .replace(/(<link[^>]+rel="icon"[^>]+href="\/api\/v1\/pwa\/favicon)(")/g, `$1?v=${fav}$2`)
    .replace(/(<link[^>]+rel="apple-touch-icon"[^>]+href="\/api\/v1\/pwa\/apple-touch-icon\.png)(")/g, `$1?v=${icon2}$2`)
    .replace(/(<link[^>]+rel="manifest"[^>]+href="\/api\/v1\/pwa\/manifest\.webmanifest)(")/g, `$1?v=${manifest}$2`)
    .replace(/(<meta[^>]+name="apple-mobile-web-app-title"[^>]+content=")[^"]*(")/g, `$1${esc(short)}$2`)
    .replace(/(<meta[^>]+property="og:site_name"[^>]+content=")[^"]*(")/g, `$1${esc(name)}$2`))
}

export default defineNitroPlugin((nitro) => {
  nitro.hooks.hook("render:html", async (html, { event }) => {
    const path = (event.path || "/").split("?")[0] || "/"
    const [meta, look] = await Promise.all([
      json<{ title: string; description: string; image_url: string; origin?: string }>(`${api}/api/v1/share-meta?path=${encodeURIComponent(path)}`),
      json<Look>(`${api}/api/v1/appearance`),
    ])
    if (look) brand(html, look)
    if (!meta?.title) return
    // Behind nginx this server sees only 127.0.0.1:342x, and a preview image there never loads in Zalo / Facebook
    // (owner, 2026-11-07): a local host takes the app's public address from the API (signup PublicURL).
    const host = getRequestHeader(event, "x-forwarded-host") || getRequestHeader(event, "host") || "app.3rdvn.io.vn"
    const local = /^(127\.|localhost)/
    const origin = !local.test(host) ? `https://${host}` : meta.origin && !local.test(meta.origin.replace(/^https?:\/\//, "")) ? meta.origin : `http://${host}`
    const abs = (u: string) => (/^https?:\/\//.test(u) ? u : origin + (u.startsWith("/") ? u : `/${u}`))
    const image = meta.image_url ? abs(meta.image_url) : ""
    const tags = [
      `<title>${esc(meta.title)}</title>`,
      `<meta name="description" content="${esc(meta.description)}">`,
      // The whole link, query included: each invite link (/signup?ref=RD…) is its own preview for Zalo instead of all
      // sharing /signup's cached card (owner, 2026-11-07: "zalo vẫn k nhận được").
      `<meta property="og:url" content="${esc(origin + (event.path || path).slice(0, 500))}">`,
      `<meta property="og:title" content="${esc(meta.title)}">`,
      `<meta property="og:description" content="${esc(meta.description)}">`,
      `<meta name="twitter:title" content="${esc(meta.title)}">`,
      `<meta name="twitter:description" content="${esc(meta.description)}">`,
    ]
    if (image) tags.push(`<meta property="og:image" content="${esc(image)}">`, `<meta property="og:image:secure_url" content="${esc(image)}">`, `<meta property="og:image:alt" content="${esc(meta.title)}">`, `<meta name="twitter:image" content="${esc(image)}">`)
    html.head = html.head.map((chunk) => fixed.reduce((s, re) => s.replace(re, ""), chunk))
    html.head.unshift(tags.join("\n"))
  })
})
