import { api, quietUnauthorized } from "~/lib/api/client"
import { queryClient } from "~/lib/query/client"

// Đăng xuất: end the session on the server, drop everything cached and go straight to the sign-in page, without the
// app reloading itself (lib/api/client quietUnauthorized). Used by the phone "Tôi" page and the account menus.
export function useSignOut(options?:{redirectTo?:string}) {
  const session = useSessionStore()
  const tenant = useTenantStore()
  const busy = ref(false)
  async function signOut() {
    if (busy.value) return
    busy.value = true
    quietUnauthorized(true)
    queryClient.cancelQueries().catch(() => {})
    try {
      await api("/api/v1/auth/logout", { method: "POST" })
    } catch {
      // the session is cleared here even if the server already ended it
    }
    session.reset()
    tenant.reset()
    queryClient.clear()
    await navigateTo(options?.redirectTo||"/auth/reconcile", { replace: true })
    quietUnauthorized(false)
    busy.value = false
  }
  return { signOut, busy }
}
