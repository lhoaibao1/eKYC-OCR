// Calls from the contract site (econtract.…). Like the eKYC site it has no app session: the app's one-time link
// (?token=) is traded on arrival for a signing session kept in this tab's sessionStorage, and the link is dead after
// that. Without either there is nothing here: the page says the link does not exist.
import { ApiError } from "~/lib/api/client"

const KEY = "econtract_session"

export type Opened = { session: string } | { missing: "none" | "used" }

function saved(): string {
  try {
    return sessionStorage.getItem(KEY) ?? ""
  } catch {
    return ""
  }
}

export async function openSession(): Promise<Opened> {
  const url = new URL(window.location.href)
  const link = url.searchParams.get("token")
  if (link) {
    url.searchParams.delete("token")
    window.history.replaceState(null, "", url.pathname + url.search)
    const res = await fetch("/api/v1/econtract/open", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ token: link }) })
    const payload = await res.json().catch(() => ({}))
    if (!res.ok) {
      const held = saved() // the same tab reloading the link it already used
      if (held) return { session: held }
      return { missing: payload.error?.code === "contract_link_used" ? "used" : "none" }
    }
    try {
      sessionStorage.setItem(KEY, payload.data.session)
    } catch {}
    return { session: payload.data.session as string }
  }
  const held = saved()
  return held ? { session: held } : { missing: "none" }
}

export function closeSession() {
  try {
    sessionStorage.removeItem(KEY)
  } catch {}
}

export async function econtract<T>(path: string, token: string, init: { method?: string; body?: unknown } = {}): Promise<T> {
  const res = await fetch(`/api/v1/econtract/${path}`, {
    method: init.method ?? "GET",
    headers: { "X-Contract-Token": token, ...(init.body === undefined ? {} : { "content-type": "application/json" }) },
    body: init.body === undefined ? undefined : JSON.stringify(init.body),
  })
  const payload = await res.json().catch(() => ({}))
  if (!res.ok) throw new ApiError(res.status, payload.error?.code ?? "error", payload.error?.message ?? res.statusText)
  return payload as T
}
