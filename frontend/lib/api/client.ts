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

let redirecting = false

export async function api<T>(path: string, init: { method?: string; body?: unknown; headers?: Record<string, string> } = {}): Promise<T> {
  const headers: Record<string, string> = { ...(init.headers ?? {}) }
  const isForm = typeof FormData !== "undefined" && init.body instanceof FormData // files: the browser sets the type
  if (init.body !== undefined && !isForm) headers["content-type"] = "application/json"
  const res = await fetch(path, {
    method: init.method ?? "GET",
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
      if (!window.location.pathname.startsWith("/auth/login")) {
        window.location.assign(payload.error?.code === "session_expired" ? "/auth/login?reason=idle" : "/auth/login")
      }
    }
    throw new ApiError(res.status, payload.error?.code ?? "error", payload.error?.message ?? res.statusText)
  }
  return payload
}
