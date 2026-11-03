// Report pages: who am I and what may I do. A dropped request is not "signed out" — the page's own requests retry and
// a real sign-out still answers 401, which sends the person to sign in (lib/api/client.ts).
export default defineNuxtRouteMiddleware(async () => {
  const session = useSessionStore()
  const tenant = useTenantStore()
  await Promise.all([session.load(), tenant.load()])
  if (!session.user && session.unreachable) return
  if (!session.user) return navigateTo("/auth/reconcile")
  if (!tenant.context) await tenant.load(true)
})
