import type { ListFilters } from "~/lib/table/filter"

const KEYS = ["q", "status", "from", "to", "campaign", "project", "publisher", "advertiser"] as const
type Key = (typeof KEYS)[number]

function text(value: unknown) {
  return typeof value === "string" ? value : ""
}
const blank = (): ListFilters => ({ q: "", status: "", from: "", to: "", campaign: "", project: "", publisher: "", advertiser: "" })

// List filters live with the page that is open, not in the address (owner, 2026-10-05: reloading or switching
// tab must reset them). A link that carries filters (?status=…, from a notification or another page) applies
// them once; they are then taken out of the address, so a reload starts clean. Leaving the page drops them
// (plugins/list-filters.client.ts).
export function useQueryFilters() {
  const route = useRoute()
  const router = useRouter()
  const state = useState<Record<string, ListFilters>>("list-filters", () => ({}))

  // First use on this page: take filters handed over in the address, then clean the address.
  if (!state.value[route.path]) {
    const seeded = blank()
    let found = false
    for (const k of KEYS) {
      const v = text(route.query[k])
      if (v) {
        seeded[k as Key] = v
        found = true
      }
    }
    state.value = { ...state.value, [route.path]: seeded }
    if (found && import.meta.client) {
      const rest: Record<string, string> = {}
      for (const [key, value] of Object.entries(route.query)) {
        if (!KEYS.includes(key as Key) && typeof value === "string") rest[key] = value
      }
      // After the page has read what it needs from the address (e.g. Tạo link reads ?campaign once).
      queueMicrotask(() => void router.replace({ query: rest }))
    }
  }

  const filters = computed<ListFilters>(() => state.value[route.path] ?? blank())

  function set(patch: Partial<ListFilters>) {
    const next = { ...(state.value[route.path] ?? blank()) }
    for (const [key, value] of Object.entries(patch)) next[key as Key] = value ?? ""
    state.value = { ...state.value, [route.path]: next }
  }

  function clear() {
    state.value = { ...state.value, [route.path]: blank() }
  }

  return { filters, set, clear }
}
