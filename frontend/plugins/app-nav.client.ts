import { appHistoryMode, rememberPage } from "~/composables/useAppBack"

// Installed iPhone app: no browser history to swipe through (see composables/useAppBack.ts).
export default defineNuxtPlugin(() => {
  if (!appHistoryMode()) return
  const router = useRouter()
  const replace = router.replace.bind(router)
  router.push = ((to: Parameters<typeof router.push>[0]) => replace(to)) as typeof router.push
  router.afterEach((to, from) => {
    if (from.matched.length && from.fullPath !== to.fullPath) rememberPage(from.fullPath)
  })
})
