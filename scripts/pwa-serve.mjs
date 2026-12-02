// Web server of the phone PWA (repo lhoaibao1/3RDHub-Vietnam---PWA, owner 2026-11-24: "đưa nó về pwa"): the Expo web
// export is static files, served here behind nginx, which keeps /api/ on the API itself (same origin, no CORS).
//   node scripts/pwa-serve.mjs <dir> <port> [webPort]
// webPort: the HUB web (Nuxt) for the pages the PWA does not have but people reach by link on a phone — e-mail links
// (đặt lại mật khẩu, xác nhận đăng ký / đổi email), legal pages, /xac-thuc, /auth/… — and that web's own files.
// Files as they are; any other path is a screen of the app → index.html. index.html and sw.js are never cached (a new
// build reaches everyone at once); _expo/ files carry a content hash, so they are cached for a year.
import http from "node:http"
import fs from "node:fs"
import path from "node:path"

const [dirArg, portArg, webArg] = process.argv.slice(2)
const WEB_PATHS = /^\/(reset-password|verify-email|confirm-email|auth|terms|privacy|xac-thuc|dk|_nuxt)(\/|$|\?)/
if (!dirArg || !portArg) {
  console.error("usage: node pwa-serve.mjs <dir> <port>")
  process.exit(2)
}
const root = path.resolve(dirArg)
const types = {
  ".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
  ".json": "application/json", ".webmanifest": "application/manifest+json", ".png": "image/png", ".jpg": "image/jpeg",
  ".svg": "image/svg+xml", ".ico": "image/x-icon", ".ttf": "font/ttf", ".woff": "font/woff", ".woff2": "font/woff2", ".map": "application/json",
}

function send(res, file, head) {
  const ext = path.extname(file)
  const name = path.basename(file)
  const cache = name === "index.html" || name === "sw.js" || name === "manifest.webmanifest" ? "no-cache"
    : file.includes(`${path.sep}_expo${path.sep}`) ? "public, max-age=31536000, immutable" : "public, max-age=3600"
  const stat = fs.statSync(file)
  res.writeHead(200, { "Content-Type": types[ext] || "application/octet-stream", "Content-Length": stat.size, "Cache-Control": cache, "X-Content-Type-Options": "nosniff" })
  if (head) return res.end()
  fs.createReadStream(file).pipe(res)
}

http.createServer((req, res) => {
  if (req.method !== "GET" && req.method !== "HEAD") {
    res.writeHead(405).end()
    return
  }
  let rel
  try {
    rel = decodeURIComponent((req.url || "/").split("?")[0])
  } catch {
    rel = "/"
  }
  if (webArg && WEB_PATHS.test(rel)) {
    const p = http.request({ host: "127.0.0.1", port: Number(webArg), path: req.url, method: req.method, headers: req.headers }, (r) => {
      res.writeHead(r.statusCode || 502, r.headers)
      r.pipe(res)
    })
    p.on("error", () => res.writeHead(502).end())
    req.pipe(p)
    return
  }
  if (rel === "/healthz") {
    res.writeHead(200, { "Content-Type": "text/plain" }).end("ok")
    return
  }
  const file = path.join(root, path.normalize(rel))
  const inside = file === root || file.startsWith(root + path.sep)
  if (inside && fs.existsSync(file) && fs.statSync(file).isFile()) return send(res, file, req.method === "HEAD")
  // A missing file under _expo/, assets/ or _nuxt/ (the old phone build) is an old bundle, not a screen: 404, so the browser does not run HTML as JS.
  if (/^\/(_expo|assets|_nuxt)\//.test(rel)) {
    res.writeHead(404).end()
    return
  }
  send(res, path.join(root, "index.html"), req.method === "HEAD")
}).listen(Number(portArg), "127.0.0.1", () => console.log(`pwa ${root} on 127.0.0.1:${portArg}`))
