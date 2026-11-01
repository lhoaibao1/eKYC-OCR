// doisoat.3rdvn.io.vn (owner, 2026-10-30): only the Đối soát report lives there (pages/bi.vue, its own frame, desktop),
// never the HUB. Signing in works as on app.3rdvn.io.vn; every other page leads back to the report.
// No HUB page (owner, 2026-10-31): the account lives in the report (Cài đặt → Tài khoản của tôi).
const open = ["/bi", "/unc", "/auth/", "/reset-password", "/privacy", "/terms"]
export default defineNuxtRouteMiddleware((to) => {
  if (!import.meta.client || !window.location.hostname.startsWith("doisoat.")) return
  if(to.path==='/auth/login')return navigateTo({path:'/auth/reconcile',query:to.query},{replace:true})
  if (!open.some((p) => to.path.startsWith(p))) return navigateTo({ path: "/bi" }, { replace: true })
})
