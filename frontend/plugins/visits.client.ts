import { api } from "~/lib/api/client"

// Access history: each app page a signed-in person opens is recorded (path only, never the query string).
// Best effort — a failed record never gets in the way.
export default defineNuxtPlugin(() => {
  const router = useRouter()
  router.afterEach((to) => {
    if (to.meta.layout !== "tenant") return // app pages only (sign-in, eKYC and legal pages are not recorded)
    api("/api/v1/tenant/account/visit", { method: "POST", body: { path: to.path } }).catch(() => {})
  })
})
