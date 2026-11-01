// /favicon.ico — Safari, Zalo, Google and old bookmarks ask for this file, not the head link: it is the tab icon set
// in Cài đặt → Thương hiệu (owner, 2026-10-27: "favicon sửa 7 kiếp nó vẫn là như cũ"), else the default one
// (public/favicon-default.ico).
const api = process.env.HUB_API || (process.env.PORT === "3421" ? "http://127.0.0.1:3411" : "http://127.0.0.1:3410")

export default defineEventHandler(async (event) => {
  setHeader(event, "Cache-Control", "public, max-age=300")
  try {
    const look = await fetch(`${api}/api/v1/appearance`, { signal: AbortSignal.timeout(1500) }).then((r) => r.json() as Promise<{ data?: { favicon_url?: string } }>)
    const url = look.data?.favicon_url || ""
    if (url.startsWith("/api/") && !url.startsWith("//")) {
      const res = await fetch(api + url, { signal: AbortSignal.timeout(3000) })
      if (res.ok) {
        setHeader(event, "Content-Type", res.headers.get("content-type") || "image/png")
        return Buffer.from(await res.arrayBuffer())
      }
    }
  } catch {
    /* the default below */
  }
  return sendRedirect(event, "/favicon-default.ico", 302)
})
