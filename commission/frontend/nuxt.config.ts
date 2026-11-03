// App Đối soát (doisoat.3rdvn.io.vn) — its own Nuxt app, apart from the HUB (owner, 2026-11-03: "tách thư mục code đó
// ra riêng đừng để chung vào"; spec docs/DOISOAT_TACH_RIENG.md). Nothing here imports ../../frontend.
// DOISOAT_API: the API this build talks to (Prod :3450, UAT :3451). DOISOAT_OUTPUT_DIR: where the build goes.
const apiTarget = process.env.DOISOAT_API || "http://127.0.0.1:3450"

export default defineNuxtConfig({
  compatibilityDate: "2026-09-26",
  ssr: false,
  srcDir: ".",
  app: {
    head: {
      title: "PowerBI - 3RDHub Vietnam",
      viewport: "width=device-width, initial-scale=1, viewport-fit=cover",
      htmlAttrs: { lang: "vi", class: "pbi" },
      meta: [
        { name: "description", content: "3RDHub Vietnam — Cổng Đối soát." },
        { name: "theme-color", content: "#ffffff" },
        { name: "robots", content: "noindex, nofollow" },
      ],
      link: [{ rel: "icon", href: "/api/v1/pwa/favicon" }],
    },
  },
  css: ["~/assets/pbi-feedback.css"],
  modules: ["@pinia/nuxt"],
  components: [
    { path: "~/components/ui", pathPrefix: false },
    { path: "~/components/feedback", pathPrefix: false },
  ],
  spaLoadingTemplate: "spa-loading-template.html",
  devServer: { host: "127.0.0.1", port: 3462 },
  nitro: {
    ...(process.env.DOISOAT_OUTPUT_DIR ? { output: { dir: process.env.DOISOAT_OUTPUT_DIR } } : {}),
    routeRules: {
      "/**": {
        headers: {
          "X-Content-Type-Options": "nosniff",
          "X-Frame-Options": "DENY",
          "Referrer-Policy": "strict-origin-when-cross-origin",
          "Permissions-Policy": "camera=(), microphone=(), geolocation=()",
        },
      },
      "/api/**": { proxy: `${apiTarget}/api/**` },
    },
  },
})
