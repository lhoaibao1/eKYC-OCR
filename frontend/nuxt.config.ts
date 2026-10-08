import tailwindcss from "@tailwindcss/vite"

import { movedPath, routeMoves } from "./lib/routeMoves"

function movedRouteRules() {
  const rules: Record<string, { redirect: { to: string; statusCode: number } }> = {}
  for (const [from, to] of routeMoves) {
    rules[from] = { redirect: { to, statusCode: 301 } }
    rules[`${from}/**`] = { redirect: { to: `${to}/**`, statusCode: 301 } }
  }
  return rules
}

export default defineNuxtConfig({
  hooks: {
    // Page files stay where they are; their addresses follow the menu folders (lib/routeMoves.ts).
    "pages:extend"(pages) {
      for (const page of pages) {
        const next = page.path ? movedPath(page.path) : null
        if (next) page.path = next
      }
    },
  },
  compatibilityDate: "2026-09-26",
  ssr: false,
  srcDir: ".",
  css: ["~/assets/css/main.css"],
  app: { head: {
    // The app is a SPA, so link previews (Zalo, Facebook, Messenger) read these tags from the HTML shell.
    title: "3RDVN HUB",
    htmlAttrs: { lang: "vi" },
    meta: [
      { name: "zalo-platform-site-verification", content: "RDE54Q_bDmrUxRiaWDir7NxKlXsIecL2CJSv" },
      { name: "description", content: "3RDVN HUB — nền tảng affiliate: chiến dịch, tạo link, theo dõi đơn hàng và hoa hồng." },
      { name: "theme-color", content: "#011e6c" },
      { property: "og:type", content: "website" },
      { property: "og:site_name", content: "3RDVN HUB" },
      { property: "og:locale", content: "vi_VN" },
      { property: "og:url", content: "https://app.3rdvn.io.vn/" },
      { property: "og:title", content: "3RDVN HUB" },
      { property: "og:description", content: "Nền tảng affiliate: chiến dịch, tạo link, theo dõi đơn hàng và hoa hồng." },
      { property: "og:image", content: "https://app.3rdvn.io.vn/og-image.png?v=1" },
      { property: "og:image:secure_url", content: "https://app.3rdvn.io.vn/og-image.png?v=1" },
      { property: "og:image:type", content: "image/png" },
      { property: "og:image:width", content: "1200" },
      { property: "og:image:height", content: "630" },
      { property: "og:image:alt", content: "Logo 3RDVN" },
      { name: "twitter:card", content: "summary_large_image" },
      { name: "twitter:title", content: "3RDVN HUB" },
      { name: "twitter:image", content: "https://app.3rdvn.io.vn/og-image.png?v=1" },
    ],
    link: [{ rel: "stylesheet", href: "/astra/astra.css?v=22" }, { rel: "stylesheet", href: "/themes/hub-themes.css?v=22" }, { rel: "icon", type: "image/png", sizes: "32x32", href: "/favicon-32x32.png" }, { rel: "apple-touch-icon", href: "/apple-touch-icon.png" }],
  } },
  modules: ["@pinia/nuxt"],
  // Nuxt prefixes auto-imports by directory, so layout/Shell.vue is LayoutShell, not Shell.
  // Layouts import AppShell explicitly. Only design-system folders skip the prefix (shadcn-vue).
  components: [
    { path: "~/components/ui", pathPrefix: false },
    { path: "~/components/data", pathPrefix: false },
    { path: "~/components/feedback", pathPrefix: false },
    { path: "~/components/charts", pathPrefix: false },
    { path: "~/components/affiliate", pathPrefix: false },
    { path: "~/components/account", pathPrefix: false },
    { path: "~/components/ekyc", pathPrefix: false },
  ],
  vite: { plugins: [tailwindcss()] },
  devServer: { host: "127.0.0.1", port: 3412 },
  nitro: {
    routeRules: {
      // Addresses used to start with /app (bookmarks, emails, notifications, saved banner links).
      "/app": { redirect: { to: "/dashboard", statusCode: 301 } },
      "/app/**": { redirect: { to: "/**", statusCode: 301 } },
      // Pages moved under their menu folder (lib/routeMoves.ts); a direct load of an old address is redirected.
      ...movedRouteRules(),
      "/**": {
        headers: {
          "X-Content-Type-Options": "nosniff",
          "X-Frame-Options": "DENY",
          "Referrer-Policy": "strict-origin-when-cross-origin",
          "Permissions-Policy": "camera=(self), microphone=(), geolocation=()", // camera: live portrait for eKYC
        },
      },
      "/api/**": { proxy: "http://127.0.0.1:3410/api/**" },
      // Short tracking links (https://<link domain>/t/<code>) — the API records the click and redirects.
      "/t/**": { proxy: "http://127.0.0.1:3410/api/v1/track/**" },
      // Versioned (?v=) static files: browsers and the Cloudflare edge keep them for a year.
      "/mascot/**": { headers: { "Cache-Control": "public, max-age=31536000, immutable" } },
      "/astra/**": { headers: { "Cache-Control": "public, max-age=31536000, immutable" } },
      "/themes/**": { headers: { "Cache-Control": "public, max-age=31536000, immutable" } },
      // eKYC engines (card OCR, face landmarks): large, versioned by folder, read on the device only.
      "/ocr/**": { headers: { "Cache-Control": "public, max-age=2592000" } },
      "/mediapipe/**": { headers: { "Cache-Control": "public, max-age=2592000" } },
      "/favicon*": { headers: { "Cache-Control": "public, max-age=604800" } },
      "/apple-touch-icon.png": { headers: { "Cache-Control": "public, max-age=604800" } },
      "/og-image.png": { headers: { "Cache-Control": "public, max-age=86400" } },
      "/zxing_reader.wasm": { headers: { "Cache-Control": "public, max-age=31536000, immutable" } },
    },
  },
})
