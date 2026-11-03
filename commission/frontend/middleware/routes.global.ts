// Only the report lives here (owner, 2026-10-30). The old HUB sign-in address leads to this app's sign-in page; any
// other address leads to the report.
const open = ["/bi", "/unc", "/auth/reconcile"]
export default defineNuxtRouteMiddleware((to) => {
  if (to.path === "/") return
  if (to.path === "/auth/login") return navigateTo({ path: "/auth/reconcile", query: to.query }, { replace: true })
  if (!open.some((p) => to.path === p || to.path.startsWith(`${p}/`))) return navigateTo({ path: "/bi" }, { replace: true })
})
