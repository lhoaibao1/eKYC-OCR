import { flatNav, tenantNav } from "~/lib/navigation"
import { moduleForPath } from "~/lib/licensing/routes"
import { api } from "~/lib/api/client"

export default defineNuxtRouteMiddleware(async (to) => {
  const session = useSessionStore()
  await session.load()
  if (!session.user) return navigateTo("/auth/login")
  const tenant = useTenantStore()
  await tenant.load()
  // A member who has to identify themselves goes straight to the eKYC site with a fresh one-time link; after
  // sending it they use the app normally while it waits for approval.
  if (tenant.context?.kyc_required && import.meta.client) {
    try {
      const res = await api<{ data: { url: string } }>("/api/v1/tenant/account/kyc/handoff", { method: "POST" })
      return navigateTo(res.data.url, { external: true, replace: true })
    } catch {
      if (to.path !== "/account/identity") return navigateTo({ path: "/account/identity", query: { required: "1" } })
    }
  }
  // eKYC switched off: the identity details are typed in by hand instead.
  if (tenant.context?.identity_required && to.path !== "/account/identity") {
    return navigateTo({ path: "/account/identity", query: { required: "1" } })
  }
  // Then the bank account and personal tax code, so commission can be paid.
  if (tenant.context?.payment_required && to.path !== "/account/payment") {
    return navigateTo({ path: "/account/payment", query: { required: "1" } })
  }
  // The unit requires 2-step sign-in for this person and they have not set it up yet.
  if (tenant.context?.twofa_required && to.path !== "/setting/security") {
    return navigateTo({ path: "/setting/security", query: { required: "1" } })
  }
  // Pages a person has no right to are hidden from the menu and closed by address too.
  const page = flatNav(tenantNav).filter((i) => to.path === i.to || to.path.startsWith(`${i.to}/`)).sort((a, b) => b.to.length - a.to.length)[0]
  if (page && page.to !== "/dashboard" && useAccess().visibility(page) === "hide") {
    return navigateTo("/dashboard")
  }
  const module = moduleForPath(to.path)
  if (module && module !== "dashboard" && tenant.modules[module] !== true) {
    return navigateTo({ path: "/dashboard", query: { locked: module } })
  }
})
