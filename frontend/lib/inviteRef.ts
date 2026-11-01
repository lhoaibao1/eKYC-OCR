// Link mời CTV (owner, 2026-10-28): the invite code from /signup?ref=… is kept on this device for 30 days, so it is
// still there after a detour through Google / Microsoft sign-in (which drops the address) or a later visit, and the
// newcomer lands in the right TeamLead's / AM's line (backend/server/member_invite.go).
const KEY = "hub_invite_ref"
const DAYS = 30

export function rememberRef(code: unknown) {
  const v = String(code ?? "").trim()
  if (!v) return
  try { localStorage.setItem(KEY, JSON.stringify({ v, at: Date.now() })) } catch {}
}

export function rememberedRef(): string {
  try {
    const raw = JSON.parse(localStorage.getItem(KEY) || "null") as { v?: string; at?: number } | null
    if (raw?.v && raw.at && Date.now() - raw.at < DAYS * 864e5) return raw.v
  } catch {}
  return ""
}
