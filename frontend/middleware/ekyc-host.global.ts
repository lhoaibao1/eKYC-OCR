// On the eKYC domain (ekyc.…) only the eKYC page exists; everything else there leads to it.
export default defineNuxtRouteMiddleware((to) => {
  if (!import.meta.client || !window.location.hostname.startsWith("ekyc.")) return
  if (!to.path.startsWith("/ekyc")) return navigateTo({ path: "/ekyc", query: to.query }, { replace: true })
})
