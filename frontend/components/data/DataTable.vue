<script setup lang="ts">
import { ChevronDown, ChevronUp, Columns3, FileDown } from "lucide-vue-next"
import { downloadTable, type ExportExtra } from "~/lib/tableExport"
import { useMediaQuery } from "@vueuse/core"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import {
  FlexRender,
  getCoreRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useVueTable,
  type ColumnDef,
  type PaginationState,
  type Row,
  type SortingState,
} from "@tanstack/vue-table"

const props = withDefaults(
  defineProps<{
    rows: Record<string, unknown>[]
    columns: ColumnDef<Record<string, unknown>, unknown>[]
    nowrap?: boolean
    bare?: boolean
    loading?: boolean
    error?: string
    emptyTitle?: string
    emptyBody?: string
    manualSorting?: boolean
    manualPagination?: boolean
    pageCount?: number
    sorting?: SortingState
    pagination?: PaginationState
    tableKey?: string // columns of this table are chosen and ordered by the Admin (saved for the unit)
    exportName?: string // shows "Xuất Excel": the rows after filters, the visible columns (lib/tableExport.ts)
    exportExtra?: ExportExtra // columns only the file carries (e.g. the member's TeamLead / AM)
    rowClick?: (row: Record<string, unknown>) => void // a tap on a row opens the page's own detail (AGENTS.md §4)
  }>(),
  {
    nowrap: true,
    bare: false,
    loading: false,
    error: "",
    emptyTitle: "Chưa có dữ liệu",
    emptyBody: "Không có dòng nào khớp bộ lọc này.",
    manualSorting: false,
    manualPagination: false,
  },
)
const emit = defineEmits<{
  "update:sorting": [SortingState]
  "update:pagination": [PaginationState]
}>()

const sorting = ref<SortingState>(props.sorting ?? [])
const pagination = ref<PaginationState>(props.pagination ?? { pageIndex: 0, pageSize: 10 })

watch(
  () => props.sorting,
  (value) => {
    if (value) sorting.value = value
  },
)
watch(
  () => props.pagination,
  (value) => {
    if (value) pagination.value = value
  },
)
watch(
  () => props.rows.length,
  () => {
    if (!props.manualPagination && pagination.value.pageIndex !== 0) {
      pagination.value = { ...pagination.value, pageIndex: 0 }
    }
  },
)

// Chosen columns. Columns without an id/accessor or with an empty header (row actions) always stay, at the end.
type Def = ColumnDef<Record<string, unknown>, unknown> & { id?: string; accessorKey?: string }
const colKey = (c: Def) => String(c.id ?? c.accessorKey ?? "")
const configurable = (c: Def) => Boolean(colKey(c)) && typeof c.header === "string" && c.header !== ""
const { can } = useAccess()
const client = useQueryClient()
const colPath = computed(() => `/api/v1/tenant/table-columns/${props.tableKey}`)
const colQuery = useQuery({
  queryKey: computed(() => [colPath.value]),
  queryFn: () => api<{ data: { columns: string[]; default: string[]; saved_at?: number } }>(colPath.value),
  enabled: computed(() => Boolean(props.tableKey)),
  staleTime: 60_000,
})
// Columns marked meta.optional are offered in the chooser but start hidden (so a table can offer many columns
// without opening wide); the unit's saved choice, when there is one, decides.
const optional = (c: Def) => Boolean((c as { meta?: { optional?: boolean } }).meta?.optional)
const defaultKeys = computed(() => {
  const server = colQuery.data.value?.data.default ?? []
  return server.length ? server : (props.columns as Def[]).filter((c) => configurable(c) && !optional(c)).map(colKey)
})
// A column marked meta.added ("2026-10-10") that came after the unit saved its choice shows anyway, in its own place
// (owner, 2026-10-10: a Publisher column was added and nobody saw it — the saved choice hid every new column).
const added = (c: Def) => (c as { meta?: { added?: string } }).meta?.added
const chosen = computed(() => {
  const saved = colQuery.data.value?.data.columns ?? []
  if (!saved.length) return defaultKeys.value
  const at = (colQuery.data.value?.data.saved_at ?? 0) * 1000
  const out = [...saved]
  const all = (props.columns as Def[]).filter(configurable)
  all.forEach((c, i) => {
    const day = added(c)
    if (!day || optional(c) || out.includes(colKey(c)) || new Date(day).getTime() <= at) return
    const before = all.slice(0, i).map(colKey).filter((k) => out.includes(k)).pop()
    out.splice(before ? out.indexOf(before) + 1 : 0, 0, colKey(c))
  })
  return out
})
const shownColumns = computed(() => {
  const all = props.columns as Def[]
  if (!props.tableKey || !chosen.value.length) return all.filter((c) => !optional(c))
  const byKey = new Map(all.filter(configurable).map((c) => [colKey(c), c]))
  const picked = chosen.value.map((k) => byKey.get(k)).filter((c): c is Def => Boolean(c))
  if (!picked.length) return all
  return [...picked, ...all.filter((c) => !configurable(c))]
})
const choices = computed(() => (props.columns as Def[]).filter(configurable).map((c) => ({ key: colKey(c), label: String(c.header) })))
const chooser = ref(false)
// Admins edit the managers' and the members' columns separately; everyone else sees their own audience's choice.
const editFor = ref<"admin" | "member" | "">("")
watch(chooser, (v) => { if (v) editFor.value = can("settings.manage") ? "admin" : "" })
const memberCols = useQuery({
  queryKey: computed(() => [colPath.value, "member"]),
  queryFn: () => api<{ data: { columns: string[]; default: string[] } }>(`${colPath.value}?for=member`),
  enabled: computed(() => chooser.value && editFor.value === "member"),
})
const chooserChosen = computed(() => (editFor.value === "member" ? memberCols.data.value?.data.columns ?? chosen.value : chosen.value))
const colSaving = ref(false)
const route = useRoute()
onMounted(() => {
  if (props.tableKey && route.query.cols === "1" && can("settings.manage")) chooser.value = true
})
async function saveColumns(keys: string[]) {
  colSaving.value = true
  try {
    const member = editFor.value === "member"
    const res = await api<{ data: { columns: string[]; default: string[] } }>(member ? `${colPath.value}?for=member` : colPath.value, { method: "PUT", body: { columns: keys } })
    client.setQueryData(member ? [colPath.value, "member"] : [colPath.value], res)
    chooser.value = false
    toast({ tone: "success", title: member ? "Đã lưu cột thành viên thấy" : "Đã lưu cột hiển thị" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    colSaving.value = false
  }
}

// Cells such as "Adv" or "Chiến dịch" turn ids into names from lists that may arrive after the rows; the table
// keeps computed cell values, so it is rebuilt when those lists come (owner, 2026-10-07: Adv showed d511ad84…).
const names = useNetworkNames()
const namesStamp = computed(() => [names.advertisers, names.projects, names.campaigns, names.publishers].map((q) => q.dataUpdatedAt.value).join(":"))
const tableRows = computed(() => {
  void namesStamp.value
  return [...props.rows]
})
const table = useVueTable({
  // Live updates replace the rows; the page being read stays where it is (owner, 2026-10-07). Filters reset it below.
  autoResetPageIndex: false,
  get data() {
    return tableRows.value
  },
  get columns() {
    return shownColumns.value
  },
  state: {
    get sorting() {
      return sorting.value
    },
    get pagination() {
      return pagination.value
    },
  },
  get manualSorting() {
    return props.manualSorting
  },
  get manualPagination() {
    return props.manualPagination
  },
  get pageCount() {
    return props.manualPagination ? (props.pageCount ?? -1) : undefined
  },
  onSortingChange: (updater) => {
    const next = typeof updater === "function" ? updater(sorting.value) : updater
    sorting.value = next
    emit("update:sorting", next)
  },
  onPaginationChange: (updater) => {
    const next = typeof updater === "function" ? updater(pagination.value) : updater
    pagination.value = next
    emit("update:pagination", next)
  },
  getCoreRowModel: getCoreRowModel(),
  getSortedRowModel: getSortedRowModel(),
  getPaginationRowModel: getPaginationRowModel(),
})

// Phones get their own layout (owner, 2026-10-07: a wide table cannot be read or swiped on a phone): each row is a
// card, its first column as the title and every other column as "label: value", read top to bottom.
const phone = useMediaQuery("(max-width: 720px)")
const headerOf = computed(() => Object.fromEntries(table.getFlatHeaders().map((h) => [h.column.id, h])))
const sortable = computed(() => table.getAllLeafColumns().filter((c) => c.getCanSort() && typeof c.columnDef.header === "string"))
const sortValue = computed(() => (sorting.value[0] ? `${sorting.value[0].id}:${sorting.value[0].desc ? "desc" : "asc"}` : ""))
// The status column sits next to the card title instead of in the list.
function statusCell(row: Row<Record<string, unknown>>) {
  return row.getVisibleCells().find((c) => c.column.id === "status")
}
// Empty cells add nothing on a phone: the title is the first column with a value, rows without one are left out.
type Cell = ReturnType<Row<Record<string, unknown>>["getVisibleCells"]>[number]
function blank(cell: Cell) {
  if (!cell.column.accessorFn) return false
  const v = cell.getValue()
  return v === null || v === undefined || (typeof v === "string" && v.trim() === "")
}
function titleCell(row: Row<Record<string, unknown>>) {
  const cells = row.getVisibleCells().filter((c) => c !== statusCell(row) && c.column.id !== "actions")
  return cells.find((c) => !blank(c)) ?? cells[0]
}
// Compact cards (owner, 2026-10-11, concept N01–N02): a card shows its title, status and at most two other fields;
// tapping it opens a sheet with every column.
function isAction(cell: Cell) {
  return cell.column.id === "actions" || !headerOf.value[cell.column.id]?.column.columnDef.header
}
function fieldCells(row: Row<Record<string, unknown>>) {
  return row.getVisibleCells().filter((c) => c !== titleCell(row) && c !== statusCell(row) && !isAction(c) && !blank(c))
}
function actionCells(row: Row<Record<string, unknown>>) {
  return row.getVisibleCells().filter((c) => isAction(c))
}
const sheetRow = ref<Row<Record<string, unknown>> | null>(null)
function openRow(row: Row<Record<string, unknown>>, ev: MouseEvent) {
  if ((ev.target as HTMLElement).closest("a, button, input, select, label")) return
  if (props.rowClick) return props.rowClick(row.original)
  sheetRow.value = row
}
function setSort(value: string) {
  const [id, dir] = value.split(":")
  table.setSorting(id ? [{ id, desc: dir === "desc" }] : [])
}

// Back to the first page when the list's filters change, and never past the last page when rows shrink.
const listFilters = useState<Record<string, unknown>>("list-filters", () => ({}))
watch(() => JSON.stringify(listFilters.value[route.path] ?? null), () => table.setPageIndex(0))
watch(
  () => props.rows.length,
  () => {
    const last = Math.max(0, table.getPageCount() - 1)
    if (!props.manualPagination && pagination.value.pageIndex > last) table.setPageIndex(last)
  },
)

const total = computed(() => (props.manualPagination ? (props.pageCount ?? 0) * pagination.value.pageSize : props.rows.length))
const start = computed(() => (props.rows.length === 0 ? 0 : pagination.value.pageIndex * pagination.value.pageSize + 1))
const end = computed(() => Math.min(props.rows.length, (pagination.value.pageIndex + 1) * pagination.value.pageSize))
function setPageSize(value: number) {
  table.setPageSize(value)
}

const exporting = ref(false)
async function exportExcel() {
  if (!props.exportName || exporting.value) return
  exporting.value = true
  try {
    const n = await downloadTable(props.exportName, table, props.exportExtra)
    toast({ tone: "success", title: `Đã xuất ${n.toLocaleString("vi-VN")} dòng` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xuất được file") })
  } finally {
    exporting.value = false
  }
}
</script>
<template>
  <component :is="bare ? 'div' : 'article'" :class="[bare ? undefined : 'nova-card', { 'dt-phone': phone }]">
    <LoadingState v-if="loading" />
    <ErrorState v-else-if="error" :title="error" body="Không hiển thị dữ liệu thay thế." />
    <template v-else>
      <div v-if="(tableKey && can('settings.manage')) || (exportName && rows.length)" class="dt-tools">
        <button v-if="exportName && rows.length" type="button" class="dt-cols" title="Tải các dòng đang lọc về file Excel" :disabled="exporting" @click="exportExcel"><FileDown :size="15" /> Xuất Excel</button>
        <button v-if="tableKey && can('settings.manage')" type="button" class="dt-cols" title="Chọn cột hiển thị" @click="chooser = true"><Columns3 :size="15" /> Cột</button>
      </div>
      <div v-if="phone" class="dt-cards">
        <label v-if="sortable.length" class="dt-cards__sort">
          <span>Sắp xếp</span>
          <select :value="sortValue" @change="setSort(($event.target as HTMLSelectElement).value)">
            <option value="">Mặc định</option>
            <template v-for="c in sortable" :key="c.id">
              <option :value="`${c.id}:desc`">{{ c.columnDef.header }} ↓</option>
              <option :value="`${c.id}:asc`">{{ c.columnDef.header }} ↑</option>
            </template>
          </select>
        </label>
        <article v-for="row in table.getRowModel().rows" :key="row.id" class="dt-card" :class="{ 'dt-card--more': fieldCells(row).length > 2 }" @click="openRow(row, $event)">
          <header class="dt-card__head">
            <div v-for="first in [titleCell(row)].filter(Boolean)" :key="first!.id" class="dt-card__title"><FlexRender :render="first!.column.columnDef.cell" :props="first!.getContext()" /></div>
            <div v-if="statusCell(row)" class="dt-card__status"><FlexRender :render="statusCell(row)!.column.columnDef.cell" :props="statusCell(row)!.getContext()" /></div>
          </header>
          <div v-for="cell in fieldCells(row).slice(0, 2)" :key="cell.id" class="dt-card__row">
            <span v-for="h in [headerOf[cell.column.id]!]" :key="h.id" class="dt-card__label"><FlexRender :render="h.column.columnDef.header" :props="h.getContext()" /></span>
            <span class="dt-card__value"><FlexRender :render="cell.column.columnDef.cell" :props="cell.getContext()" /></span>
          </div>
          <span v-if="fieldCells(row).length > 2" class="dt-card__more">Xem thêm {{ fieldCells(row).length - 2 }} thông tin ›</span>
          <div v-for="cell in actionCells(row)" :key="cell.id" class="dt-card__actions">
            <FlexRender :render="cell.column.columnDef.cell" :props="cell.getContext()" />
          </div>
        </article>
        <Teleport to="body">
          <div v-if="sheetRow" class="mx-sheet dt-sheet" role="dialog" aria-modal="true" @click.self="sheetRow = null">
            <div class="mx-sheet__panel">
              <span class="mx-sheet__grip" />
              <header class="dt-sheet__head">
                <div v-for="first in [titleCell(sheetRow)].filter(Boolean)" :key="first!.id" class="dt-sheet__title"><FlexRender :render="first!.column.columnDef.cell" :props="first!.getContext()" /></div>
                <div v-if="statusCell(sheetRow)"><FlexRender :render="statusCell(sheetRow)!.column.columnDef.cell" :props="statusCell(sheetRow)!.getContext()" /></div>
              </header>
              <div v-for="cell in fieldCells(sheetRow)" :key="cell.id" class="dt-sheet__row">
                <span v-for="h in [headerOf[cell.column.id]!]" :key="h.id"><FlexRender :render="h.column.columnDef.header" :props="h.getContext()" /></span>
                <b><FlexRender :render="cell.column.columnDef.cell" :props="cell.getContext()" /></b>
              </div>
              <div v-for="cell in actionCells(sheetRow)" :key="cell.id" class="dt-card__actions dt-sheet__actions">
                <FlexRender :render="cell.column.columnDef.cell" :props="cell.getContext()" />
              </div>
              <button type="button" class="mx-btn mx-btn--ghost dt-sheet__close" @click="sheetRow = null">Đóng</button>
            </div>
          </div>
        </Teleport>
      </div>
      <div v-else class="nova-table-wrap" :class="{ 'nova-table-wrap--nowrap': nowrap }" :tabindex="nowrap ? 0 : undefined" :role="nowrap ? 'region' : undefined" :aria-label="nowrap ? 'Bảng dữ liệu, cuộn ngang để xem thêm cột' : undefined">
        <table class="nova-table">
          <thead>
            <tr v-for="group in table.getHeaderGroups()" :key="group.id">
              <th v-for="header in group.headers" :key="header.id">
                <button v-if="header.column.getCanSort()" class="nova-sort" type="button" @click="header.column.toggleSorting()">
                  <FlexRender :render="header.column.columnDef.header" :props="header.getContext()" />
                  <ChevronUp v-if="header.column.getIsSorted() === 'asc'" :size="14" />
                  <ChevronDown v-else-if="header.column.getIsSorted() === 'desc'" :size="14" />
                </button>
                <FlexRender v-else :render="header.column.columnDef.header" :props="header.getContext()" />
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in table.getRowModel().rows" :key="row.id" :class="{ 'nova-row--click': rowClick }" @click="rowClick && openRow(row, $event)">
              <td v-for="cell in row.getVisibleCells()" :key="cell.id">
                <FlexRender :render="cell.column.columnDef.cell" :props="cell.getContext()" />
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <EmptyState v-if="rows.length === 0" :title="emptyTitle" :body="emptyBody" />
      <Pagination
        v-else
        :start="start"
        :end="end"
        :total="manualPagination ? total : rows.length"
        :page-size="pagination.pageSize"
        :can-previous="table.getCanPreviousPage()"
        :can-next="table.getCanNextPage()"
        @previous="table.previousPage()"
        @next="table.nextPage()"
        @update:page-size="setPageSize"
      />
    </template>
    <ColumnChooser v-if="tableKey" v-model:open="chooser" v-model:audience="editFor" :columns="choices" :chosen="chooserChosen" :defaults="defaultKeys" :saving="colSaving" @save="saveColumns" />
  </component>
</template>
<style scoped>
.nova-row--click { cursor: pointer; }
.nova-row--click:hover > td { background: var(--hub-hover, rgba(109, 74, 255, .05)); }
.nova-table-wrap--nowrap {
  min-width: 0;
  max-width: 100%;
  overflow-x: auto;
  overscroll-behavior-x: contain;
  /* Keep gestures on the browser's native scrolling path, including touch momentum. */
  -webkit-overflow-scrolling: touch;
  touch-action: pan-x pan-y pinch-zoom;
  scroll-behavior: auto;
}
.nova-table-wrap--nowrap .nova-table { width: max-content; min-width: 100%; table-layout: auto; }
.nova-table-wrap--nowrap .nova-table th, .nova-table-wrap--nowrap .nova-table td {
  white-space: nowrap;
  word-break: normal;
  overflow-wrap: normal;
}
.nova-table-wrap--nowrap:focus-visible { outline: 2px solid var(--hub-accent, var(--color-brand)); outline-offset: 2px; }

.dt-cards { display: grid; gap: 12px; }
.dt-cards__sort { display: flex; align-items: center; gap: 8px; font-size: .82rem; color: var(--hub-muted, var(--color-text-muted)); }
.dt-cards__sort select { flex: 1; min-width: 0; min-height: 44px; padding: 0 12px; font-size: 16px !important; border-radius: 14px; border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-surface, var(--color-surface)); color: var(--hub-text, var(--color-text)); font: inherit; }
.dt-card { display: grid; gap: 6px; padding: 14px 16px; border-radius: 22px; border: 0; background: var(--mx-card, var(--hub-surface, var(--color-surface))); box-shadow: var(--mx-shadow, 0 8px 24px rgba(40, 20, 90, .08)); min-width: 0; cursor: pointer; }
.dt-card__more { font-size: .76rem; font-weight: 700; color: var(--hub-accent, #6d4aff); }
.dt-sheet__head { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding-bottom: 10px; margin-bottom: 4px; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
.dt-sheet__title { font-size: 1.05rem; font-weight: 800; min-width: 0; overflow-wrap: anywhere; }
.dt-sheet__row { display: flex; justify-content: space-between; gap: 14px; padding: 9px 0; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); font-size: .88rem; }
.dt-sheet__row > span { color: var(--hub-muted, var(--color-text-muted)); flex-shrink: 0; max-width: 45%; }
.dt-sheet__row > span :deep(button) { all: unset; }
.dt-sheet__row > b { min-width: 0; text-align: right; overflow-wrap: anywhere; font-weight: 650; }
.dt-sheet__actions { justify-content: flex-start; padding: 12px 0 4px; }
.dt-sheet__close { width: 100%; margin-top: 12px; }
.dt-card__head { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding-bottom: 8px; border-bottom: 1px solid var(--mx-line, var(--hub-line, var(--color-border-default))); }
.dt-card__title { font-weight: 800; font-size: 15px; min-width: 0; overflow-wrap: anywhere; }
.dt-card__status { flex: none; }
.dt-phone.nova-card { padding: 12px 0 0; border: 0; background: transparent; box-shadow: none; }
.dt-card__row { display: grid; grid-template-columns: minmax(90px, 38%) minmax(0, 1fr); gap: 10px; align-items: baseline; font-size: 13.5px; line-height: 1.4; }
.dt-card__label { color: var(--mx-muted, var(--hub-muted, var(--color-text-muted))); font-size: 12px; overflow-wrap: anywhere; }
.dt-card__label :deep(button) { all: unset; }
.dt-card__value { min-width: 0; overflow-wrap: anywhere; text-align: right; }
.dt-card__actions { display: flex; flex-wrap: wrap; gap: 8px; justify-content: flex-end; padding-top: 4px; }
.dt-phone .dt-card__actions :deep(button), .dt-phone .dt-card__actions :deep(a) { min-height: 36px; padding: 0 12px; border-radius: 12px; background: var(--mx-violet-t, rgba(123, 77, 255, .1)); color: var(--mx-violet, #7b4dff); font-size: 13px; font-weight: 700; display: inline-flex; align-items: center; text-decoration: none; }
.dt-phone .dt-tools .dt-cols { min-height: 36px; border: 0; background: var(--mx-card, #fff); box-shadow: var(--mx-shadow); font-weight: 700; }
.dt-tools { display: flex; justify-content: flex-end; gap: 6px; margin: 0 0 6px; }
.dt-cols { display: inline-flex; align-items: center; gap: 6px; padding: 5px 12px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .82rem; cursor: pointer; }
.dt-cols:hover { border-color: var(--hub-accent, var(--color-brand)); color: var(--hub-accent, var(--color-brand)); }
</style>
