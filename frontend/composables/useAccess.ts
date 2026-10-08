import { allowed } from "~/lib/permissions"

export type NavVisibility = "show" | "locked" | "hide"

export function useAccess() {
  const tenant = useTenantStore()
  const session = useSessionStore()

  // "a|b" = either permission (e.g. Báo mất đơn: leads.read or lost_orders.manage).
  function can(permission?: string) {
    if (!permission) return true
    return permission.split("|").some((p) => allowed(tenant.context?.permissions, p))
  }

  function moduleEnabled(module?: string) {
    if (!module || module === "dashboard") return true
    return tenant.modules[module] === true
  }

  function visibility(item: { module?: string; permission?: string; wide?: boolean; security?: boolean}): NavVisibility {
    if (!tenant.loaded) return "show"
    if (item.permission && !can(item.permission)) return "hide"
    if (item.wide && tenant.context?.scope !== "TENANT") return "hide"
    if (item.security && !can("settings.manage") && (tenant.context?.twofa_mode ?? "off") === "off") return "hide"
    if (item.module && !moduleEnabled(item.module)) return "show"
    return "show"
  }

  return { can, moduleEnabled, visibility, tenant, session }
}
