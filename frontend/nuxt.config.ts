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
  css: ["~/assets/css/main.css", "~/assets/mobile-app.css", "~/assets/aurora.css"],
  app: { head: {
    // The app is a SPA, so link previews (Zalo, Facebook, Messenger) read these tags from the HTML shell.
    title: "3RDHub Vietnam",
    // No pinch / double-tap zoom: it is an app (owner, 2026-10-08: "có cái app nào mà phóng to được k").
    viewport: "width=device-width, initial-scale=1, maximum-scale=1, user-scalable=no, viewport-fit=cover",
    htmlAttrs: { lang: "vi" },
    meta: [
      { name: "zalo-platform-site-verification", content: "RDE54Q_bDmrUxRiaWDir7NxKlXsIecL2CJSv" },
      { name: "description", content: "3RDHub Vietnam — nền tảng affiliate: chiến dịch, tạo link, theo dõi đơn hàng và hoa hồng." },
      { name: "theme-color", content: "#07060f" },
      // Installed web app (owner, 2026-10-08: phones must install it): iOS reads these, Android the manifest.
      { name: "mobile-web-app-capable", content: "yes" },
      { name: "apple-mobile-web-app-capable", content: "yes" },
      { name: "apple-mobile-web-app-title", content: "3RDHub" },
      { name: "apple-mobile-web-app-status-bar-style", content: "black-translucent" },
      { property: "og:type", content: "website" },
      { property: "og:site_name", content: "3RDHub Vietnam" },
      { property: "og:locale", content: "vi_VN" },
      { property: "og:url", content: "https://app.3rdvn.io.vn/" },
      { property: "og:title", content: "3RDHub Vietnam" },
      { property: "og:description", content: "Nền tảng affiliate: chiến dịch, tạo link, theo dõi đơn hàng và hoa hồng." },
      { property: "og:image", content: "https://app.3rdvn.io.vn/og-image.png?v=1" },
      { property: "og:image:secure_url", content: "https://app.3rdvn.io.vn/og-image.png?v=1" },
      { property: "og:image:type", content: "image/png" },
      { property: "og:image:width", content: "1200" },
      { property: "og:image:height", content: "630" },
      { property: "og:image:alt", content: "Logo 3RDHub Vietnam" },
      { name: "twitter:card", content: "summary_large_image" },
      { name: "twitter:title", content: "3RDHub Vietnam" },
      { name: "twitter:image", content: "https://app.3rdvn.io.vn/og-image.png?v=1" },
    ],
    link: [{ rel: "preconnect", href: "https://fonts.googleapis.com" }, { rel: "stylesheet", href: "https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600;700&display=swap" }, { rel: "stylesheet", href: "/astra/astra.css?v=23" }, { rel: "stylesheet", href: "/themes/hub-themes.css?v=23" }, { rel: "icon", href: "/api/v1/pwa/favicon" }, { rel: "apple-touch-icon", href: "/api/v1/pwa/apple-touch-icon.png" }, { rel: "manifest", href: "/api/v1/pwa/manifest.webmanifest" },
      // iPhone launch screens and the app icon follow Cài đặt → Giao diện → Ứng dụng điện thoại (backend/server/pwa.go).
      { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-440-956-3.png", media: "(device-width: 440px) and (device-height: 956px) and (-webkit-device-pixel-ratio: 3) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-402-874-3.png", media: "(device-width: 402px) and (device-height: 874px) and (-webkit-device-pixel-ratio: 3) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-420-912-3.png", media: "(device-width: 420px) and (device-height: 912px) and (-webkit-device-pixel-ratio: 3) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-430-932-3.png", media: "(device-width: 430px) and (device-height: 932px) and (-webkit-device-pixel-ratio: 3) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-393-852-3.png", media: "(device-width: 393px) and (device-height: 852px) and (-webkit-device-pixel-ratio: 3) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-428-926-3.png", media: "(device-width: 428px) and (device-height: 926px) and (-webkit-device-pixel-ratio: 3) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-390-844-3.png", media: "(device-width: 390px) and (device-height: 844px) and (-webkit-device-pixel-ratio: 3) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-375-812-3.png", media: "(device-width: 375px) and (device-height: 812px) and (-webkit-device-pixel-ratio: 3) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-414-896-2.png", media: "(device-width: 414px) and (device-height: 896px) and (-webkit-device-pixel-ratio: 2) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-414-896-3.png", media: "(device-width: 414px) and (device-height: 896px) and (-webkit-device-pixel-ratio: 3) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-375-667-2.png", media: "(device-width: 375px) and (device-height: 667px) and (-webkit-device-pixel-ratio: 2) and (orientation: portrait)" }, { rel: "apple-touch-startup-image", href: "/api/v1/pwa/boot-414-736-3.png", media: "(device-width: 414px) and (device-height: 736px) and (-webkit-device-pixel-ratio: 3) and (orientation: portrait)" }],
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
    { path: "~/components/mx", pathPrefix: false },
    { path: "~/components/dash", pathPrefix: false },
    { path: "~/components/integration", pathPrefix: false },
    { path: "~/components/finance", pathPrefix: false },
    { path: "~/components/au", pathPrefix: false },
  ],
  vite: {
    plugins: [tailwindcss()],
    // Each lucide icon used to be its own file: ~110 tiny requests before the app could draw (owner, 2026-10-08:
    // the phone app took 15–30 s to open). All icons now travel in one file.
    build: { rolldownOptions: { output: { codeSplitting: { groups: [{ name: "icons", test: /node_modules[\\/]lucide/ }] } } } },
  },
  // Splash while the app starts (owner, 2026-10-08: "đéo có màn hình mở app"). Static, no animation.
  spaLoadingTemplate: "spa-loading-template.html",
  devServer: { host: "127.0.0.1", port: 3412 },
  nitro: {
    // UAT builds go to their own folder (scripts/deploy-uat sets HUB_OUTPUT_DIR), so building for UAT never touches
    // the .output Prod runs from.
    ...(process.env.HUB_OUTPUT_DIR ? { output: { dir: process.env.HUB_OUTPUT_DIR } } : {}),
    routeRules: {
      // Crawling instructions must refresh after a deployment instead of staying in CDN caches.
      "/robots.txt": { headers: { "Cache-Control": "no-cache, no-store, must-revalidate" } },
      "/sitemap.xml": { headers: { "Cache-Control": "no-cache, no-store, must-revalidate" } },
      // Public canonical URLs are also available before this SPA runs JavaScript.
      "/": { headers: { Link: '<https://app.3rdvn.io.vn/>; rel="canonical"' } },
      "/auth/login": { headers: { Link: '<https://app.3rdvn.io.vn/>; rel="canonical"' } },
      "/privacy": { headers: { Link: '<https://app.3rdvn.io.vn/privacy>; rel="canonical"' } },
      "/terms": { headers: { Link: '<https://app.3rdvn.io.vn/terms>; rel="canonical"' } },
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
          "Permissions-Policy": "camera=(self), microphone=(self), geolocation=()", // SPA navigation retains the document policy: eKYC and AI voice request access only on user action.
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
      "/sw.js": { headers: { "Cache-Control": "no-cache", "Service-Worker-Allowed": "/" } },
      "/manifest.webmanifest": { headers: { "Cache-Control": "public, max-age=3600", "Content-Type": "application/manifest+json" } },
      "/pwa/**": { headers: { "Cache-Control": "public, max-age=604800" } },
      "/og-image.png": { headers: { "Cache-Control": "public, max-age=86400" } },
      "/zxing_reader.wasm": { headers: { "Cache-Control": "public, max-age=31536000, immutable" } },
    },
  },
})
