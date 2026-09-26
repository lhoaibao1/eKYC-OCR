import tailwindcss from "@tailwindcss/vite"

export default defineNuxtConfig({
  compatibilityDate: "2026-09-26",
  ssr: false,
  srcDir: ".",
  css: ["~/assets/css/main.css"],
  modules: ["@pinia/nuxt"],
  vite: { plugins: [tailwindcss()] },
  devServer: { host: "127.0.0.1", port: 3412 },
  nitro: {
    routeRules: {
      "/api/**": { proxy: "http://127.0.0.1:3410/api/**" },
    },
  },
})
