import { QueryClient, VueQueryPlugin } from "@tanstack/vue-query"

export default defineNuxtPlugin((nuxt) => {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  })
  nuxt.vueApp.use(VueQueryPlugin, { queryClient })
})
