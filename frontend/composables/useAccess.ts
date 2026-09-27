import { allowed } from "~/lib/permissions"

export type NavVisibility = "show" | "locked" | "hide"

export function useAccess() {
  const tenant = useTenantStore()
  const session = useSessionStore()

  function can(permission?: string) {
    if (!permission) return true
    return allowed(tenant.context?.permissions, permission)
  }

  function moduleEnabled(module?: string) {
    if (!module || module === "dashboard") return true
    return tenant.modules[module] === true
  }

  function visibility(item: { module?: string; permission?: string }): NavVisibility {
    if (!tenant.loaded) return "show"
    if (item.permission && !can(item.permission)) return "hide"
    if (item.module && !moduleEnabled(item.module)) return "locked"
    return "show"
  }

  return { can, moduleEnabled, visibility, tenant, session }
}
