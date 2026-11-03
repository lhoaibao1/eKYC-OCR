import { api } from "~/lib/api/client"

/** Hạng mục phát hành (backend/server/release_items.go): which switched features are on here. UAT has them all on;
 * Prod those the owner applied on Phát hành. Read once per page load into shared state — no vue-query here, because
 * route middleware (middleware/tenant.ts → useAccess) calls this outside any component (2026-10-30: a useQuery here
 * threw on every navigation and froze UAT). `ready` turns true once known. */
const on = ref<string[] | null>(null)
let loading: Promise<void> | null = null

function load() {
  if (loading || !import.meta.client) return
  loading = api<{ data: { on: string[] } }>("/api/v1/features")
    .then((res) => { on.value = res.data.on ?? [] })
    .catch(() => { on.value = [] })
}

export function useFeatures() {
  load()
  const feature = (key: string) => Boolean(on.value && (on.value.includes("*") || on.value.includes(key)))
  const ready = computed(() => on.value !== null)
  return { feature, ready }
}
