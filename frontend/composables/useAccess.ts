import { allowed } from "~/lib/permissions"

export type NavVisibility = "show" | "locked" | "hide"

export function useAccess() {
  const tenant = useTenantStore()
  const session = useSessionStore()
  const { feature, ready: featuresReady } = useFeatures()

  // "a|b" = either permission (e.g. Báo mất đơn: leads.read or lost_orders.manage).
  function can(permission?: string) {
    if (!permission) return true
    return permission.split("|").some((p) => allowed(tenant.context?.permissions, p))
  }

  function moduleEnabled(module?: string) {
    if (!module || module === "dashboard") return true
    return tenant.modules[module] === true
  }

  function visibility(item: { module?: string; permission?: string; wide?: boolean; security?: boolean; role?: string; roleOrAdmin?: boolean; uatOnly?: boolean; feature?: string }): NavVisibility {
    // Until the switches are known the item shows (a page that is off answers 404 anyway).
    if (item.feature && featuresReady.value && !feature(item.feature)) return "hide"
    if (item.uatOnly && !(import.meta.client && location.host.startsWith("uat-"))) return "hide"
    if (item.role && (!tenant.loaded || tenant.context?.role_code !== item.role)) {
      const admin = item.roleOrAdmin && tenant.loaded && can("settings.manage") && tenant.context?.scope === "TENANT"
      if (!admin) return "hide"
    }
    // Rights not known yet (or the last ask was dropped): hide nothing — the server still refuses what is not allowed.
    if (!tenant.loaded || !tenant.context) return "show"
    if (item.permission && !can(item.permission)) return "hide"
    if (item.wide && tenant.context?.scope !== "TENANT") return "hide"
    if (item.security && !can("settings.manage") && (tenant.context?.twofa_mode ?? "off") === "off") return "hide"
    if (item.module && !moduleEnabled(item.module)) return "show"
    return "show"
  }

  return { can, moduleEnabled, visibility, tenant, session }
}
