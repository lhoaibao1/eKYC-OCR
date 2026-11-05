<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import type { ColumnDef } from "@tanstack/vue-table"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage, moduleLabel } from "~/lib/copy"
import { matchRow } from "~/lib/table/filter"
import type { SelectOption } from "~/components/ui/Select.vue"
import type { ExportExtra } from "~/lib/tableExport"

const props = withDefaults(defineProps<{
  title: string
  module: string
  path: string
  columns: ColumnDef<Record<string, unknown>, unknown>[]
  description?: string
  search?: boolean
  statusOptions?: SelectOption[]
  dateField?: string
  campaigns?: boolean
  projects?: boolean
  publishers?: boolean
  advertisers?: boolean
  nowrap?: boolean
  market?: boolean
  extraFilter?: (row: Record<string, unknown>) => boolean // page-specific filters (the #filters slot)
  extraActive?: boolean
  tableKey?: string // defaults to the list's API path
  exportExtra?: ExportExtra // columns only the Excel file carries
  rowClick?: (row: Record<string, unknown>) => void // opens the page's detail dialog
}>(), { nowrap: true })
const tableKey = computed(() => props.tableKey || props.path.replace(/^\/api\/v1\//, "").replace(/[^a-z0-9]+/g, "."))
const emit = defineEmits<{ clearFilters: [] }>()

const query = useQuery({
  queryKey: [props.path],
  queryFn: () => api<{ data: Record<string, unknown>[] }>(props.path),
})
const { filters } = useQueryFilters()
const rows = computed(() => (query.data.value?.data ?? []).filter((row) => matchRow(row, filters.value, props.dateField) && (!props.extraFilter || props.extraFilter(row))))
const error = computed(() => (query.error.value instanceof ApiError ? localizeMessage(query.error.value.message) : query.isError.value ? "Máy chủ không trả danh sách này." : ""))
const slots = useSlots()
const showFilters = computed(() => Boolean(slots.filters || props.search || props.statusOptions?.length || props.dateField || props.campaigns || props.projects || props.publishers || props.advertisers))
const look = useAppearance()
const mine = useLook()
// Phones (concept N01, 2026-10-11): the gradient header and one column, whatever the computer style is.
const phone = usePhone()
const ui = computed(() => (phone.value ? "astra" : mine.value?.ui_system || "astra"))
</script>
<template>
  <div class="record-system" :class="{ 'mx-page record-system--phone': phone }" :data-ui="ui">
    <MxHero v-if="phone" :title="title" fallback="/menu" />
    <div v-if="phone && $slots.actions" class="record-system__phone-actions"><slot name="actions" /></div>
    <header v-else-if="phone" hidden />
    <header v-else-if="ui === 'executive'" class="record-system__exec">
      <div>
        <p>{{ moduleLabel(module) }}</p>
        <h1>{{ title }}</h1>
      </div>
      <div class="record-system__actions"><slot name="actions" /></div>
    </header>
    <header v-else-if="ui === 'perspective'" class="record-system__edit">
      <p>{{ moduleLabel(module) }}</p>
      <h1>{{ title }}</h1>
      <p v-if="description">{{ description }}</p>
      <div class="record-system__actions"><slot name="actions" /></div>
    </header>
    <header v-else-if="ui === 'charm'" class="record-system__charm">
      <p>{{ moduleLabel(module) }}</p>
      <h1>{{ title }}</h1>
      <div class="record-system__actions"><slot name="actions" /></div>
    </header>
    <header v-else-if="ui === 'bento'" class="record-system__bento">
      <h1>{{ title }}</h1>
      <p>{{ moduleLabel(module) }}</p>
      <div class="record-system__actions"><slot name="actions" /></div>
    </header>
    <div v-else class="nova-pagehead">
      <PageHeader :eyebrow="moduleLabel(module)" :title="title" :description="description" />
      <div class="nova-pagehead__actions"><slot name="actions" /></div>
    </div>

    <slot name="before" />

    <div v-if="market">
      <LoadingState v-if="query.isPending.value" />
      <ErrorState v-else-if="error" :title="error" body="Thử tải lại trang." />
      <slot v-else name="catalog" :rows="rows" />
    </div>
    <div v-else-if="ui === 'executive'" class="record-system__split">
      <article class="nova-card">
        <FilterBar v-if="showFilters" :search="search" :status-options="statusOptions" :date="Boolean(dateField)" :campaigns="campaigns" :projects="projects" :publishers="publishers" :advertisers="advertisers" :extra-active="extraActive" @clear="emit('clearFilters')"><slot name="filters" /></FilterBar>
        <DataTable bare :nowrap="nowrap" :rows="rows" :columns="columns" :loading="query.isPending.value" :error="error" :table-key="tableKey" :export-name="title" :export-extra="exportExtra" :row-click="rowClick" />
      </article>
      <slot name="catalog" :rows="rows" />
    </div>
    <div v-else-if="ui === 'bento'" class="record-system__mosaic">
      <slot name="catalog" :rows="rows" />
      <article class="nova-card">
        <FilterBar v-if="showFilters" :search="search" :status-options="statusOptions" :date="Boolean(dateField)" :campaigns="campaigns" :projects="projects" :publishers="publishers" :advertisers="advertisers" :extra-active="extraActive" @clear="emit('clearFilters')"><slot name="filters" /></FilterBar>
        <DataTable bare :nowrap="nowrap" :rows="rows" :columns="columns" :loading="query.isPending.value" :error="error" :table-key="tableKey" :export-name="title" :export-extra="exportExtra" :row-click="rowClick" />
      </article>
    </div>
    <div v-else>
      <slot name="catalog" :rows="rows" />
      <h2 v-if="$slots.catalog && ui === 'astra'" class="nova-wh__title">Bảng quản lý</h2>
      <article class="nova-card" :class="{ 'record-system__edge': ui === 'perspective', 'record-system__round': ui === 'charm' }">
        <FilterBar v-if="showFilters" :search="search" :status-options="statusOptions" :date="Boolean(dateField)" :campaigns="campaigns" :projects="projects" :publishers="publishers" :advertisers="advertisers" :extra-active="extraActive" @clear="emit('clearFilters')"><slot name="filters" /></FilterBar>
        <DataTable bare :nowrap="nowrap" :rows="rows" :columns="columns" :loading="query.isPending.value" :error="error" :table-key="tableKey" :export-name="title" :export-extra="exportExtra" :row-click="rowClick" />
      </article>
    </div>
  </div>
</template>
<style scoped>
.record-system { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; }
.record-system--phone { display: flex; flex-direction: column; gap: 14px; }
.record-system--phone > :not(.mx-hero) { margin-left: 16px; margin-right: 16px; }
.record-system__phone-actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: -40px; position: relative; z-index: 2; }
/* Phone: no desktop card around the filters and the list; the list is the floating cards themselves. */
.record-system--phone article.nova-card { padding: 0 !important; border: 0 !important; background: transparent !important; box-shadow: none !important; border-radius: 0 !important; }
.record-system--phone :deep(.filterbar) { display: flex; flex-direction: column; gap: 10px; padding: 0; border: 0; background: transparent; }
.record-system--phone :deep(.filterbar input:not([type="checkbox"])), .record-system--phone :deep(.filterbar select) { min-height: 48px; font-size: 16px !important; border-radius: 14px !important; }
.record-system--phone :deep(.filterbar__more) { min-height: 38px; padding: 0 16px !important; border: 0 !important; border-radius: 999px; background: var(--mx-card); box-shadow: var(--mx-shadow); font-weight: 700; }
.record-system--phone :deep(.filterbar--open) { padding: 14px 16px; border-radius: 24px; background: var(--mx-card); box-shadow: var(--mx-shadow); }
.record-system--phone > :deep(section.nova-card) { border: 0 !important; border-radius: 24px !important; background: var(--mx-card) !important; box-shadow: var(--mx-shadow); padding: 16px !important; }
.record-system--phone :deep(section.nova-card input:not([type="checkbox"])) { min-height: 48px; font-size: 16px !important; border-radius: 14px !important; }
.record-system--phone :deep(section.nova-card button.h-9) { height: 48px; border-radius: 14px; font-weight: 800; }
.record-system--phone :deep(.nova-field__label) { font-size: 12.5px; font-weight: 600; color: var(--mx-muted); }
/* A wide table scrolls inside its card; without min-width: 0 it stretched the page past the screen and got cut off. */
.record-system > *, .record-system__bento > *, .record-system__split > * { min-width: 0; }
.record-system__exec, .record-system__bento, .record-system__charm, .record-system__edit { display: flex; flex-wrap: wrap; gap: 12px; align-items: end; justify-content: space-between; }
.record-system__exec { border-bottom: 2px solid var(--hub-accent, currentColor); padding-bottom: 8px; }
.record-system__bento { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); align-items: start; }
.record-system__charm h1 { font-size: 2rem; }
.record-system__edit { display: block; max-width: 40rem; border-left: 4px solid var(--hub-accent, currentColor); padding-left: 16px; }
.record-system__split { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr); gap: 16px; }
.record-system__mosaic { display: grid; gap: 12px; }
.record-system__round { border-radius: 28px; overflow: hidden; }
.record-system__edge { border-left: 4px solid var(--hub-accent, currentColor); }
.record-system__actions { display: flex; gap: 8px; flex-wrap: wrap; }
@media (max-width: 1024px) {
  .record-system__split, .record-system__bento { grid-template-columns: 1fr; }
}
</style>
