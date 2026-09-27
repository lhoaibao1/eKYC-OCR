import type { ListFilters } from "~/lib/table/filter"

const KEYS = ["q", "status", "from", "to", "campaign", "project", "publisher", "advertiser"] as const

function text(value: unknown) {
  return typeof value === "string" ? value : ""
}

export function useQueryFilters() {
  const route = useRoute()
  const router = useRouter()

  const filters = computed<ListFilters>(() => ({
    q: text(route.query.q),
    status: text(route.query.status),
    from: text(route.query.from),
    to: text(route.query.to),
    campaign: text(route.query.campaign),
    project: text(route.query.project),
    publisher: text(route.query.publisher),
    advertiser: text(route.query.advertiser),
  }))

  let draft: Record<string, string | string[]> | null = null
  let queued = false

  function snapshot() {
    const next: Record<string, string | string[]> = {}
    for (const [key, value] of Object.entries(route.query)) {
      if (typeof value === "string") next[key] = value
      else if (Array.isArray(value)) next[key] = value.filter((item): item is string => typeof item === "string")
    }
    return next
  }

  function apply(next: Record<string, string | string[]>, patch: Partial<ListFilters>) {
    for (const [key, value] of Object.entries(patch)) {
      if (!value) delete next[key]
      else next[key] = value
    }
  }

  function set(patch: Partial<ListFilters>) {
    if (!draft) draft = snapshot()
    apply(draft, patch)
    if (!queued) {
      queued = true
      queueMicrotask(() => {
        const next = draft
        draft = null
        queued = false
        if (next) void router.replace({ query: next })
      })
    }
  }

  function clear() {
    const next: Record<string, string | string[]> = {}
    for (const [key, value] of Object.entries(route.query)) {
      if (KEYS.includes(key as (typeof KEYS)[number])) continue
      if (typeof value === "string") next[key] = value
    }
    void router.replace({ query: next })
  }

  return { filters, set, clear }
}
