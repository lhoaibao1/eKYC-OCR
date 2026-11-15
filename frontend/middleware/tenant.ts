import { flatNav, tenantNav } from "~/lib/navigation"
import { moduleForPath } from "~/lib/licensing/routes"
import { api } from "~/lib/api/client"

export default defineNuxtRouteMiddleware(async (to) => {
  const session = useSessionStore()
  const tenant = useTenantStore()
  // Who am I and what may I do, asked at the same time: each round trip through Cloudflare costs up to ~1 s on a
  // phone (owner, 2026-10-08: the app took long to open).
  await Promise.all([session.load(), tenant.load()])
  // The server could not be reached (a dropped request, not "signed out"): go on to the page — its own requests try
  // again, and a real sign-out still answers 401 there, which sends the person to sign in (lib/api/client).
  if (!session.user && session.unreachable) return
  if (!session.user) return navigateTo(to.path==='/bi'||import.meta.client&&location.hostname.startsWith('doisoat.')?'/auth/reconcile':'/auth/login')
  // Asked before signing in (no session yet), or the last ask was dropped: ask again now.
  if (!tenant.context) await tenant.load(true)
  // Still unknown (unreachable): no gate below can be decided, so none closes the page.
  if (!tenant.context) return
  // Before anything else: agree to the terms and the processing of personal data (Nghị định 356, owner 2026-11-15).
  if (tenant.context?.consent_required) {
    if (to.path !== "/account/consent") return navigateTo("/account/consent")
    return
  }
  if (to.path === "/account/consent") return navigateTo("/dashboard")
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
