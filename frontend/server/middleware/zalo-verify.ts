// Zalo checks domain ownership by fetching /zalo_verifier<code>.html from the site root. The code is saved in
// Settings → Đăng nhập (Zalo); the API answers only for that code.
export default defineEventHandler(async (event) => {
  const match = /^\/zalo_verifier([A-Za-z0-9_-]{6,80})\.html$/.exec(event.path.split("?")[0] ?? "")
  if (!match) return
  const res = await fetch(`http://127.0.0.1:3410/api/v1/auth/oauth/zalo/site-verify/${match[1]}`)
  if (!res.ok) {
    setResponseStatus(event, 404)
    return "Not found"
  }
  setResponseHeader(event, "content-type", "text/html; charset=utf-8")
  return await res.text()
})
