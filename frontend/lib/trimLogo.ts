// A brand logo with its empty margins cut by the server (backend/server/image_trim.go, owner 2026-11-15: the padded
// 3RDVN robot logo showed tiny in page headers). Only uploaded brand assets; anything else is returned as it is.
export const trimLogo = (url?: string | null) => (url && url.startsWith("/api/v1/brand-assets/") && !url.includes("?") ? `${url}?trim=1` : url || "")
