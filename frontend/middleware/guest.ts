export default defineNuxtRouteMiddleware(async (to) => {
  const session = useSessionStore()
  await session.load()
  if (!session.user) return
  return navigateTo(to.path==='/auth/reconcile'||import.meta.client&&location.hostname.startsWith('doisoat.')?'/bi':'/dashboard')
})
