import { useQuery } from "@tanstack/vue-query"
import { queryClient } from "~/lib/query/client"
import { api } from "~/lib/api/client"

export type Appearance = {
  ui_system: "astra" | "bento" | "executive" | "charm" | "perspective"
  color_mode: "light" | "dark"
  product_name: string
  browser_title: string
  tagline: string
  sidebar_title: string
  logo_url: string
  favicon_url: string
  topbar_logo_url: string
  sidebar_logo_url: string
  sidebar_mark_url: string
  sidebar_logo_dark_url?: string
  sidebar_mark_dark_url?: string
  accent: string
  logo_sizes?: { wide: number; mark: number }
  // The installed phone app (Cài đặt → Giao diện → Ứng dụng điện thoại).
  app?: PwaApp
}
export type PwaApp = { icon_url: string; splash_url: string; splash_bg: string; splash_size: number; short_name: string }

export const uiSystems = [
  { id: "astra", name: "Astra", note: "Sidebar trái, trang nằm bên phải" },
  { id: "bento", name: "Bento", note: "Menu thành các khối nằm ngang trên đầu" },
  { id: "executive", name: "Executive", note: "Thanh icon hẹp, góc vuông, chữ gọn" },
  { id: "charm", name: "Charm", note: "Sidebar nổi, bo lớn, trang nằm trong khung" },
  { id: "perspective", name: "Perspective", note: "Masthead trên cùng, menu chữ in hoa" },
] as const

export function useAppearance() {
  return useQuery({
    queryKey: ["appearance"],
    queryFn: () => api<{ data: Appearance }>("/api/v1/appearance"),
    staleTime: 15_000,
  })
}

/** Logo sizes in % of the logo cell. Up to 100 % the logo fills more of the cell; above it the logo is scaled up
 *  past the cell (the cell's height is the top bar's, so a bigger logo cannot fit by height alone). */
export function setLogoSizes(wide: number, mark: number) {
  const root = document.documentElement
  root.style.setProperty("--logo-wide", `${Math.min(wide, 100)}%`)
  root.style.setProperty("--logo-wide-scale", String(Math.max(1, wide / 100)))
  root.style.setProperty("--logo-mark", `${Math.min(mark, 100)}%`)
  root.style.setProperty("--logo-mark-scale", String(Math.max(1, mark / 100)))
}

/** The unit's appearance with the signed-in person's own interface and light/dark on top (their choice wins). */
export function effectiveAppearance(row: Appearance): Appearance {
  const pref = useSessionStore().uiPref
  return {
    ...row,
    ui_system: (pref?.ui_system || row.ui_system) as Appearance["ui_system"],
    color_mode: (pref?.color_mode || row.color_mode) as Appearance["color_mode"],
  }
}

export function applyAppearance(unit?: Appearance) {
  if (!import.meta.client || !unit) return
  const row = effectiveAppearance(unit)
  const root = document.documentElement
  // The launch screen colour, for the splash drawn before the app has loaded (spa-loading-template.html).
  try {
    localStorage.setItem("hub_splash_bg", unit.app?.splash_bg || "#011e6c")
  } catch {}
  const control = window.location.pathname.startsWith("/control")
  root.classList.toggle("hub-astra", !control)
  if (control) {
    delete root.dataset.ui
    delete root.dataset.mode
    delete root.dataset.themeReady
    return
  }
  root.dataset.ui = row.ui_system || "astra"
  root.dataset.mode = row.color_mode || "dark"
  // Phones run the "VIP Aurora" app (owner, 2026-10-24, assets/aurora.css): always the dark ground, its own colours.
  const phoneApp = root.classList.contains("phone") || window.matchMedia("(max-width: 767px)").matches
  root.classList.toggle("aurora", phoneApp)
  if (phoneApp) root.dataset.mode = "dark"
  const custom = Boolean(row.accent) || row.ui_system !== "astra" || row.color_mode !== "dark"
  if (custom) root.dataset.themeReady = "1"
  else delete root.dataset.themeReady
  if (row.accent && !phoneApp) root.style.setProperty("--hub-accent", row.accent)
  else root.style.removeProperty("--hub-accent")
  setLogoSizes(row.logo_sizes?.wide ?? 100, row.logo_sizes?.mark ?? 100)
  // doisoat.3rdvn.io.vn keeps its own tab title (UatBadge.vue; owner, 2026-10-31: "PowerBI - 3RDHub Vietnam").
  if (!window.location.hostname.startsWith("doisoat.")) document.title = row.browser_title || row.product_name || "3RDHub Vietnam"
  // The tab icon is the head link to /api/v1/pwa/favicon (the server answers with the configured one); swapping
  // it here made it jump between the default and the configured icon on every page change.
}

/** The look this person actually sees: the unit's appearance with their own interface and light/dark on top. */
export function useLook() {
  const query = useAppearance()
  const session = useSessionStore()
  return computed(() => {
    const row = query.data.value?.data
    if (!row) return undefined
    return {
      ...row,
      ui_system: (session.uiPref?.ui_system || row.ui_system) as Appearance["ui_system"],
      color_mode: (session.uiPref?.color_mode || row.color_mode) as Appearance["color_mode"],
    }
  })
}

export function useAppearanceApply() {
  const query = useAppearance()
  const session = useSessionStore()
  watch([() => query.data.value?.data, () => session.uiPref], ([row]) => applyAppearance(row), { immediate: true, deep: true })
  return query
}

/** Save the person's own interface / light-dark (no permission needed); "" goes back to the unit default. */
export async function saveUIPref(patch: { ui_system?: string; color_mode?: string }) {
  const session = useSessionStore()
  const before = { ...session.uiPref }
  session.uiPref = { ...session.uiPref, ...patch }
  try {
    const res = await api<{ data: { ui_system: string; color_mode: string } }>("/api/v1/auth/ui-pref", { method: "PUT", body: patch })
    session.uiPref = res.data
  } catch (err) {
    session.uiPref = before
    throw err
  }
}

export async function saveAppearance(patch: Partial<Appearance>) {
  const current = queryClient.getQueryData<{ data: Appearance }>(["appearance"])?.data
  const body = { ...(current ?? {}), ...patch }
  const saved = await api<{ data: Appearance }>("/api/v1/tenant/appearance", { method: "PUT", body })
  queryClient.setQueryData(["appearance"], saved)
  applyAppearance(saved.data)
  return saved.data
}
