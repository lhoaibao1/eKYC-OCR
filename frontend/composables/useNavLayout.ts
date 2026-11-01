import type { Component } from "vue"
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { navIcon } from "~/lib/navIcons"
import { movedPath } from "~/lib/routeMoves"
import { defaultTenantMenu, flatNav, tenantNav, type MenuEntry, type NavItem } from "~/lib/navigation"

// The tenant menu: pages on their own and folders of pages, as saved in Settings (or the default). It only
// arranges entries; which ones a person sees is still decided by permissions and the license.
export type ResolvedEntry =
  | { type: "link"; key: string; item: NavItem }
  | { type: "folder"; key: string; label: string; icon: Component; iconKey: string; items: NavItem[] }

export const navLayoutKey = ["/api/v1/tenant/nav-layout"]
// Appearance and permissions live inside Settings, so they are not menu entries (a saved layout that still lists them drops them).
export const tenantPages = new Map(flatNav(tenantNav).filter((item) => !item.inSettings).map((item) => [item.to, item]))

function page(path: string, icon?: string): NavItem | null {
  const base = tenantPages.get(path)
  if (!base) return null
  return icon && icon !== base.iconKey ? { ...base, icon: navIcon(icon, base.icon), iconKey: icon } : base
}

/** Saved entries (or the default) with every known page present exactly once. */
export function normalizeMenu(saved: MenuEntry[] | null | undefined): MenuEntry[] {
  const source = saved?.length ? saved : defaultTenantMenu
  const placed = new Set<string>()
  const out: MenuEntry[] = []
  // Menus saved before the /app prefix was dropped still name "/app/…" pages.
  // …and before pages moved under their menu folder (lib/routeMoves.ts).
  const bare = (p: string) => {
    const q = p.replace(/^\/app(?=\/|$)/, "")
    return movedPath(q) ?? q
  }
  for (const raw of source) {
    const entry: MenuEntry = raw.type === "link" ? { ...raw, path: bare(raw.path) } : { ...raw, items: raw.items.map((it) => ({ ...it, path: bare(it.path) })) }
    if (entry.type === "link") {
      if (!tenantPages.has(entry.path) || placed.has(entry.path)) continue
      placed.add(entry.path)
      out.push({ ...entry })
    } else {
      const items = entry.items.filter((it) => tenantPages.has(it.path) && !placed.has(it.path))
      items.forEach((it) => placed.add(it.path))
      out.push({ ...entry, items: items.map((it) => ({ ...it })) })
    }
  }
  // Pages added after the menu was saved go into the folder the default menu gives them, right after a page they
  // sit beside there (owner, 2026-10-07: "Khoán hoa hồng" landed at the very bottom of a saved menu). Only a page
  // with no such folder goes to the end.
  for (const path of tenantPages.keys()) {
    if (placed.has(path)) continue
    placed.add(path)
    const home = defaultTenantMenu.find((e) => e.type === "folder" && e.items.some((it) => it.path === path))
    if (home?.type === "folder") {
      const siblings = home.items.map((it) => it.path)
      const before = siblings.slice(0, siblings.indexOf(path)).reverse()
      const folder = out.find((e): e is Extract<MenuEntry, { type: "folder" }> => e.type === "folder" && e.items.some((it) => siblings.includes(it.path)))
      if (folder) {
        const anchor = before.map((p) => folder.items.findIndex((it) => it.path === p)).find((i) => i >= 0)
        // The first page of a folder goes before the sibling that follows it, not to the end (2026-10-20, Nạp hoa hồng).
        const after = siblings.slice(siblings.indexOf(path) + 1).map((p) => folder.items.findIndex((it) => it.path === p)).find((i) => i >= 0)
        folder.items.splice(anchor !== undefined ? anchor + 1 : after ?? folder.items.length, 0, { path })
        continue
      }
      // A whole new folder (2026-10-19, Tích hợp): its pages go together into that folder, not one by one at the end.
      out.push({ type: "folder", label: home.label, icon: home.icon, items: [{ path }] })
      continue
    }
    // A top-level page of the default menu goes right after the top-level page it follows there (2026-10-30, Đối soát
    // under Tổng quan), else to the end.
    const at = defaultTenantMenu.findIndex((e) => e.type === "link" && e.path === path)
    const prev = defaultTenantMenu.slice(0, Math.max(at, 0)).reverse().find((e): e is Extract<MenuEntry, { type: "link" }> => e.type === "link" && out.some((o) => o.type === "link" && o.path === e.path))
    const idx = at >= 0 && prev ? out.findIndex((o) => o.type === "link" && o.path === prev.path) : -1
    if (idx >= 0) out.splice(idx + 1, 0, { type: "link", path })
    else out.push({ type: "link", path })
  }
  // Owner correction: the reconciliation viewer belongs under Finance, including layouts saved during rollout.
  // This is a display migration only; it does not overwrite the tenant's other menu choices.
  const path = "/doi-soat"
  const cleaned = out.filter((e) => e.type !== "link" || e.path !== path).map((e) => e.type === "folder" ? { ...e, items: e.items.filter((it) => it.path !== path) } : e)
  const finance = cleaned.find((e): e is Extract<MenuEntry, { type: "folder" }> => e.type === "folder" && e.label.trim().toLocaleLowerCase("vi") === "tài chính")
  if (finance) finance.items.unshift({ path })
  else cleaned.push({ type: "folder", label: "Tài chính", icon: "coins", items: [{ path }] })
  return cleaned
}

export function resolveMenu(entries: MenuEntry[]): ResolvedEntry[] {
  return entries.flatMap((entry, i): ResolvedEntry[] => {
    if (entry.type === "link") {
      const item = page(entry.path, entry.icon)
      return item ? [{ type: "link", key: entry.path, item }] : []
    }
    const items = entry.items.flatMap((it) => page(it.path, it.icon) ?? [])
    return [{ type: "folder", key: `folder-${i}-${entry.label}`, label: entry.label, iconKey: entry.icon || "folder", icon: navIcon(entry.icon), items }]
  })
}

export function useNavLayout(enabled: MaybeRefOrGetter<boolean> = true) {
  const query = useQuery({
    queryKey: navLayoutKey,
    queryFn: () => api<{ data: { entries: MenuEntry[] } | null }>("/api/v1/tenant/nav-layout"),
    staleTime: 60_000,
    enabled: computed(() => toValue(enabled)),
  })
  const entries = computed(() => normalizeMenu(query.data.value?.data?.entries))
  const menu = computed(() => resolveMenu(entries.value))
  return { query, entries, menu }
}
