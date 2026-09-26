import { moduleForPath } from "~/lib/licensing/routes"

export default defineNuxtRouteMiddleware(async (to) => {
  const session = useSessionStore()
  await session.load()
  if (!session.user) return navigateTo("/login")
  const tenant = useTenantStore()
  await tenant.load()
  const module = moduleForPath(to.path)
  if (module && module !== "dashboard" && tenant.modules[module] !== true) {
    return navigateTo({ path: "/app/dashboard", query: { locked: module } })
  }
})
