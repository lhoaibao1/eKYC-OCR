export default defineNuxtRouteMiddleware(async () => {
  const session = useSessionStore()
  await session.load()
  if (!session.user) return navigateTo("/login")
  if (!session.platformRole) return navigateTo("/app/dashboard")
})
