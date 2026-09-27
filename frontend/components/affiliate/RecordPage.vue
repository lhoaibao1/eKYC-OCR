<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import type { ColumnDef } from "@tanstack/vue-table"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage, moduleLabel } from "~/lib/copy"
import { matchRow } from "~/lib/table/filter"
import type { SelectOption } from "~/components/ui/Select.vue"

const props = defineProps<{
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
}>()

const query = useQuery({
  queryKey: [props.path],
  queryFn: () => api<{ data: Record<string, unknown>[] }>(props.path),
})
const { filters } = useQueryFilters()
const rows = computed(() => (query.data.value?.data ?? []).filter((row) => matchRow(row, filters.value, props.dateField)))
const error = computed(() => (query.error.value instanceof ApiError ? localizeMessage(query.error.value.message) : query.isError.value ? "Máy chủ không trả danh sách này." : ""))
const showFilters = computed(() => Boolean(props.search || props.statusOptions?.length || props.dateField || props.campaigns || props.projects || props.publishers || props.advertisers))
</script>
<template>
  <div class="grid gap-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <PageHeader :eyebrow="moduleLabel(module)" :title="title" :description="description" />
      <div class="flex shrink-0 flex-wrap gap-2"><slot name="actions" /></div>
    </div>
    <slot name="before" />
    <FilterBar
      v-if="showFilters"
      :search="search"
      :status-options="statusOptions"
      :date="Boolean(dateField)"
      :campaigns="campaigns"
      :projects="projects"
      :publishers="publishers"
      :advertisers="advertisers"
    />
    <DataTable :rows="rows" :columns="columns" :loading="query.isPending.value" :error="error" />
  </div>
</template>
