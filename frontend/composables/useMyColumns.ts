import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { computed, reactive, ref, toValue, watch, type MaybeRefOrGetter } from "vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { useSessionStore } from "~/stores/session"
import { useTenantStore } from "~/stores/tenant"
import { toast } from "~/stores/toast"

// Personal table columns (owner, 2026-11-07: "làm tất cả các modules"): each person picks, per table, which columns
// show and in what order. Saved on the server per person + unit (GET/PUT/DELETE /api/v1/tenant/my-columns);
// localStorage is only a cache so the table opens with the person's columns before the answer comes back.
//
// What is saved is the HIDDEN list plus the order, so a column the app adds later still shows. An `optional` column
// is hidden until the person turns it on (it counts as "turned on" once it is in their saved order and not hidden).
// A `required` column can never be hidden. `show: false` = the column does not exist right now (e.g. only for wide
// screens or admins): it is left out of the chooser and the table but keeps its saved place.
//
//   const cols = useMyColumns("ds.taxes.vat", [
//     { key: "period", label: "Kỳ" },
//     { key: "partner", label: "Đối tác", required: true },
//     { key: "vat", label: "Tiền VAT", cls: "n" },
//   ])
//   // template: <th v-for="c in cols.shown" :key="c.key" :class="c.cls">{{ c.label }}</th>
//   //           <td :colspan="cols.colspan(1)">…</td>   (1 = fixed cells such as a checkbox column)
//   //           <BiColumns :cols="cols" />
//
// The result is a reactive object: use `cols.shown`, `cols.open = true`… — do not destructure it.

export type ColDef = {
  key: string
  label: string
  /** Class for both <th> and <td>, e.g. "n" for numbers. */
  cls?: string
  /** Always shown, locked in the chooser. Put the first column here so "Tổng" in a tfoot has a home. */
  required?: boolean
  /** false = not available right now (left out of the chooser and the table). */
  show?: boolean
  /** Hidden until the person turns it on. */
  optional?: boolean
}

type Saved = { order: string[]; hidden: string[]; updated_at?: number }
type AllSaved = Record<string, Saved>

export const MY_COLUMNS_PATH = "/api/v1/tenant/my-columns"

function cacheKey(userId: string, table: string) {
  return `ds-cols:${userId}:${table}`
}
function readCache(userId: string, table: string): Saved | null {
  if (!userId) return null
  try {
    const raw = localStorage.getItem(cacheKey(userId, table))
    if (!raw) return null
    const v = JSON.parse(raw) as Saved
    return Array.isArray(v?.order) && Array.isArray(v?.hidden) ? v : null
  } catch {
    return null
  }
}
function writeCache(userId: string, table: string, v: Saved | null) {
  if (!userId) return
  try {
    if (v) localStorage.setItem(cacheKey(userId, table), JSON.stringify(v))
    else localStorage.removeItem(cacheKey(userId, table))
  } catch {
    /* private window or blocked storage: the server copy is enough */
  }
}

/** Defs in the person's order: saved order first (unknown keys ignored), a key missing from it goes right after its predecessor in defs. */
function ordered(defs: ColDef[], order: string[]): ColDef[] {
  const byKey = new Map(defs.map((d) => [d.key, d]))
  const list = [...new Set(order)].filter((k) => byKey.has(k))
  defs.forEach((d, i) => {
    if (list.includes(d.key)) return
    let at = 0
    for (let p = i - 1; p >= 0; p--) {
      const x = list.indexOf(defs[p]!.key)
      if (x >= 0) { at = x + 1; break }
    }
    list.splice(at, 0, d.key)
  })
  return list.map((k) => byKey.get(k)!)
}

function isOn(d: ColDef, saved: Saved | null): boolean {
  if (d.required) return true
  if (!saved) return !d.optional
  if (saved.hidden.includes(d.key)) return false
  return d.optional ? saved.order.includes(d.key) : true
}

export function useMyColumns(tableKey: string, defs: MaybeRefOrGetter<ColDef[]>) {
  const session = useSessionStore()
  const tenant = useTenantStore()
  const client = useQueryClient()
  const userId = computed(() => session.user?.id || "")
  const tenantId = computed(() => tenant.context?.tenant?.id || "")
  // One shared query for every table on the page (and every page): the answer holds all of the person's tables.
  const queryKey = computed(() => [MY_COLUMNS_PATH, tenantId.value, userId.value])
  const query = useQuery({
    queryKey,
    queryFn: () => api<{ data: AllSaved }>(MY_COLUMNS_PATH),
    staleTime: Infinity,
    enabled: computed(() => !!userId.value),
  })
  const saved = computed<Saved | null>(() => {
    const d = query.data.value?.data
    if (d) return d[tableKey] ?? null
    return readCache(userId.value, tableKey)
  })
  // Keep the cache in step with the server (a choice reset on another device clears it here too).
  watch(() => query.data.value?.data, (d) => { if (d) writeCache(userId.value, tableKey, d[tableKey] ?? null) })

  /** Every column available now, in the app's order — for sort, search, detail views. */
  const all = computed(() => toValue(defs).filter((d) => d.show !== false))
  /** The person's columns: their order, minus the hidden ones. */
  const shown = computed(() => {
    const s = saved.value
    return ordered(all.value, s?.order ?? []).filter((d) => isOn(d, s))
  })
  /** Every available column in the person's order with on/off — what the chooser lists. */
  const choice = computed(() => {
    const s = saved.value
    return ordered(all.value, s?.order ?? []).map((d) => ({ ...d, on: isOn(d, s) }))
  })
  /** Default view (no saved choice) — what "Mặc định" goes back to. */
  const defaults = computed(() => all.value.map((d) => ({ ...d, on: isOn(d, null) })))
  const open = ref(false)

  function setLocal(v: Saved | null) {
    client.setQueryData<{ data: AllSaved }>(queryKey.value, (old) => {
      const data = { ...(old?.data ?? {}) }
      if (v) data[tableKey] = v
      else delete data[tableKey]
      return { data }
    })
    writeCache(userId.value, tableKey, v)
  }

  /** Save the person's choice: `order` = every key in their order (shown and hidden), `hidden` = the keys turned off. */
  async function save(order: string[], hidden: string[]) {
    const req = new Set(toValue(defs).filter((d) => d.required).map((d) => d.key))
    // Keep the place of columns not available right now (show: false), so they come back where they were.
    const rest = (saved.value?.order ?? []).filter((k) => !order.includes(k) && toValue(defs).some((d) => d.key === k))
    const body = { order: [...order, ...rest], hidden: hidden.filter((k) => !req.has(k)) }
    setLocal({ ...body, updated_at: Math.floor(Date.now() / 1000) })
    try {
      await api(`${MY_COLUMNS_PATH}/${encodeURIComponent(tableKey)}`, { method: "PUT", body })
    } catch (err) {
      toast({ tone: "error", title: errorMessage(err, "Chưa lưu được cột hiển thị") })
      void client.invalidateQueries({ queryKey: [MY_COLUMNS_PATH] })
    }
  }

  /** Back to the app's default columns for this table. */
  async function reset() {
    setLocal(null)
    try {
      await api(`${MY_COLUMNS_PATH}/${encodeURIComponent(tableKey)}`, { method: "DELETE" })
    } catch (err) {
      toast({ tone: "error", title: errorMessage(err, "Chưa đặt lại được cột hiển thị") })
      void client.invalidateQueries({ queryKey: [MY_COLUMNS_PATH] })
    }
  }

  const shownKeys = computed(() => new Set(shown.value.map((c) => c.key)))
  const isShown = (key: string) => shownKeys.value.has(key)
  /** colspan for an empty / total row: shown columns + `fixed` cells outside the chooser (checkbox, action buttons). */
  const colspan = (fixed = 0) => shown.value.length + fixed

  return reactive({ tableKey, all, shown, choice, defaults, isShown, colspan, open, save, reset })
}

export type MyColumns = ReturnType<typeof useMyColumns>
