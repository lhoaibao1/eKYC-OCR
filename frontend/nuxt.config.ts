import tailwindcss from "@tailwindcss/vite"

export default defineNuxtConfig({
  compatibilityDate: "2026-09-26",
  ssr: false,
  srcDir: ".",
  css: ["~/assets/css/main.css"],
  modules: ["@pinia/nuxt"],
  // Nuxt prefixes auto-imports by directory, so layout/Shell.vue is LayoutShell, not Shell.
  // Layouts import AppShell explicitly. Only design-system folders skip the prefix (shadcn-vue).
  components: [
    { path: "~/components/ui", pathPrefix: false },
    { path: "~/components/data", pathPrefix: false },
    { path: "~/components/feedback", pathPrefix: false },
    { path: "~/components/charts", pathPrefix: false },
    { path: "~/components/affiliate", pathPrefix: false },
  ],
  vite: { plugins: [tailwindcss()] },
  devServer: { host: "127.0.0.1", port: 3412 },
  nitro: {
    routeRules: {
      "/**": {
        headers: {
          "X-Content-Type-Options": "nosniff",
          "X-Frame-Options": "DENY",
          "Referrer-Policy": "strict-origin-when-cross-origin",
          "Permissions-Policy": "camera=(), microphone=(), geolocation=()",
        },
      },
      "/api/**": { proxy: "http://127.0.0.1:3410/api/**" },
    },
  },
})
