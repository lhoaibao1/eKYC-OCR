import type { ApiErrorBody } from "~/types/api"
import { queryClient } from "~/lib/query/client"

export class ApiError extends Error {
  status: number
  code: string
  constructor(status: number, code: string, message: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

/** Retries a call that failed on the way (no answer, or the server / Cloudflare answering 5xx), not one the server
 * refused (4xx): phones and Cloudflare drop a request now and then, and one dropped "who am I" must not sign
 * someone out or lock a page (owner, 2026-10-30: "đôi khi k load được đơn hàng"). */
export async function withRetry<T>(call: () => Promise<T>, waits = [400, 1200]): Promise<T> {
  for (let i = 0; ; i++) {
    try {
      return await call()
    } catch (err) {
      const refused = err instanceof ApiError && err.status > 0 && err.status < 500
      if (refused || i >= waits.length) throw err
      await new Promise((r) => setTimeout(r, waits[i]))
    }
  }
}

let redirecting = false
/** Signing out on purpose: the 401s of requests still in flight must not reload the whole app (owner, 2026-10-24:
 * "đăng xuất đúng lâu đúng chậm" — each sign-out restarted the app with its splash). */
export function quietUnauthorized(on: boolean) {
  redirecting = on
}

export async function api<T>(path: string, init: { method?: string; body?: unknown; headers?: Record<string, string>; signal?: AbortSignal } = {}): Promise<T> {
  const headers: Record<string, string> = { ...(init.headers ?? {}) }
  const isForm = typeof FormData !== "undefined" && init.body instanceof FormData // files: the browser sets the type
  if (init.body !== undefined && !isForm) headers["content-type"] = "application/json"
  const res = await fetch(path, {
    method: init.method ?? "GET",
    signal: init.signal,
    credentials: "include",
    headers,
    body: init.body === undefined ? undefined : isForm ? (init.body as FormData) : JSON.stringify(init.body),
  })
  const payload = (await res.json().catch(() => ({}))) as T & ApiErrorBody
  if (!res.ok) {
    if (res.status === 401 && !path.startsWith("/api/v1/auth/") && import.meta.client && !redirecting) {
      redirecting = true
      const session = useSessionStore()
      session.reset()
      useTenantStore().reset()
      queryClient.clear()
      const login=window.location.hostname.startsWith('doisoat.')||window.location.pathname==='/bi'||window.location.pathname==='/auth/reconcile'?'/auth/reconcile':'/auth/login'
      if (!window.location.pathname.startsWith(login)) {
        window.location.assign(payload.error?.code === "session_expired" ? login+"?reason=idle" : login)
      }
    }
    throw new ApiError(res.status, payload.error?.code ?? "error", payload.error?.message ?? res.statusText)
  }
  return payload
}
