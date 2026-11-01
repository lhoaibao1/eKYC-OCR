// On the contract domain (econtract.…) only the signing page exists; everything else there leads to it.
export default defineNuxtRouteMiddleware((to) => {
  if (!import.meta.client || !window.location.hostname.startsWith("econtract.")) return
  if (!to.path.startsWith("/econtract")) return navigateTo({ path: "/econtract", query: to.query }, { replace: true })
})
