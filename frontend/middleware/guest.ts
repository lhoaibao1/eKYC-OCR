export default defineNuxtRouteMiddleware(async () => {
  const session = useSessionStore()
  await session.load()
  if (!session.user) return
  return navigateTo("/dashboard")
})
