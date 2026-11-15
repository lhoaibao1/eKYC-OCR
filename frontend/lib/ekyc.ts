// Calls from the eKYC site. It has no app session. The app's link carries a one-time token (?token=) that is traded,
// on arrival, for an eKYC session kept in this tab's sessionStorage (never in the address bar); the link is dead
// after that. Without either there is nothing here: the page says the link does not exist.
import { ApiError } from "~/lib/api/client"

const KEY = "ekyc_session"

export type Opened = { session: string } | { missing: "none" | "used" }

export async function openSession(): Promise<Opened> {
  const url = new URL(window.location.href)
  const link = url.searchParams.get("token") || url.searchParams.get("t")
  if (link) {
    url.searchParams.delete("token")
    url.searchParams.delete("t")
    window.history.replaceState(null, "", url.pathname + url.search)
    const res = await fetch("/api/v1/ekyc/open", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ token: link }) })
    const payload = await res.json().catch(() => ({}))
    if (!res.ok) {
      // The same tab came back to the link it already traded (a reload after a deploy, the phone browser restoring
      // the page): carry on with the session it holds instead of saying the link was used (owner, 2026-10-08).
      const held = savedSession()
      if (held) return { session: held }
      return { missing: payload.error?.code === "kyc_link_used" ? "used" : "none" }
    }
    try {
      sessionStorage.setItem(KEY, payload.data.session)
    } catch {}
    return { session: payload.data.session as string }
  }
  const saved = savedSession()
  if (saved) return { session: saved }
  return { missing: "none" }
}

function savedSession(): string {
  try {
    return sessionStorage.getItem(KEY) ?? ""
  } catch {
    return ""
  }
}

export function closeSession() {
  try {
    sessionStorage.removeItem(KEY)
  } catch {}
}

export async function ekyc<T>(path: string, token: string, init: { method?: string; form?: FormData } = {}): Promise<T> {
  const res = await fetch(`/api/v1/ekyc/${path}`, {
    method: init.method ?? "GET",
    headers: { "X-KYC-Token": token },
    body: init.form,
  })
  const payload = await res.json().catch(() => ({}))
  if (!res.ok) throw new ApiError(res.status, payload.error?.code ?? "error", payload.error?.message ?? res.statusText)
  return payload as T
}

export type Me = { name: string; email: string; status: string; note: string; brand: string; return_url: string; consent_needed?: boolean }
export type Challenge = { id: string; steps: Action[]; seconds: number }
export type Action = "left" | "right" | "up" | "down" | "blink" | "smile" | "mouth"
export const actionLabel: Record<Action, string> = {
  left: "Quay mặt sang trái",
  right: "Quay mặt sang phải",
  up: "Ngẩng mặt lên",
  down: "Cúi mặt xuống",
  blink: "Nháy mắt",
  smile: "Cười tươi",
  mouth: "Há miệng",
}
