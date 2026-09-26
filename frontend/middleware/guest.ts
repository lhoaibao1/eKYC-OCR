export default defineNuxtRouteMiddleware(async () => {
  const session = useSessionStore()
  await session.load()
  if (!session.user) return
  if (session.platformRole) return navigateTo("/control/dashboard")
  return navigateTo("/app/dashboard")
})
