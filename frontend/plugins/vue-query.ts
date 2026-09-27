import { VueQueryPlugin } from "@tanstack/vue-query"
import { queryClient } from "~/lib/query/client"

export default defineNuxtPlugin((nuxt) => {
  nuxt.vueApp.use(VueQueryPlugin, { queryClient })
})
