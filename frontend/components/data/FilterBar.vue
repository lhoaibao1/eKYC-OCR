<script setup lang="ts">
import { ChevronDown, SlidersHorizontal } from "lucide-vue-next"
import { useDebounceFn } from "@vueuse/core"
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import type { SelectOption } from "~/components/ui/Select.vue"

const props = withDefaults(
  defineProps<{
    search?: boolean
    statusOptions?: SelectOption[]
    date?: boolean
    campaigns?: boolean
    projects?: boolean
    publishers?: boolean
    advertisers?: boolean
    extraActive?: boolean // page-specific filters in the slot are set
  }>(),
  { search: false, date: false, campaigns: false, projects: false, publishers: false, advertisers: false, extraActive: false },
)
const emit = defineEmits<{ clear: [] }>()

const { filters, set, clear } = useQueryFilters()
const searchText = ref(filters.value.q)
const writeSearch = useDebounceFn((value: string) => set({ q: value }), 250)
watch(searchText, (value) => writeSearch(value))
watch(
  () => filters.value.q,
  (value) => {
    if (value !== searchText.value) searchText.value = value
  },
)

// A filter's options are loaded only by someone allowed to read that list (Prod review, 2026-11-12).
const { can } = useAccess()
function optionsQuery(path: string, enabled: boolean, permission = "") {
  return useQuery({
    queryKey: [path],
    enabled: () => enabled && can(permission),
    queryFn: () => api<{ data: Record<string, unknown>[] }>(path),
  })
}
const campaignQuery = optionsQuery("/api/v1/campaigns", props.campaigns)
const projectQuery = optionsQuery("/api/v1/projects", props.projects, "projects.read")
const publisherQuery = optionsQuery("/api/v1/publishers", props.publishers, "publishers.read")
const advertiserQuery = optionsQuery("/api/v1/advertisers", props.advertisers, "advertisers.read")

function toOptions(rows: Record<string, unknown>[] | undefined): SelectOption[] {
  return (rows ?? [])
    .map((row) => ({ value: String(row.id ?? ""), label: String(row.name ?? row.email ?? row.id ?? "") }))
    .filter((option) => option.value)
}

const active = computed(() => Object.values(filters.value).filter(Boolean).length)
const more = ref(false) // phone: other filters folded
</script>
<template>
  <div class="nova-toolbar filterbar" :class="{ 'filterbar--open': more }">
    <Field v-if="search" label="Tìm kiếm">
      <Input v-model="searchText" placeholder="Tìm trong danh sách" />
    </Field>
    <!-- Phone: the other filters fold behind one button so the list starts right away. -->
    <button type="button" class="filterbar__more" :aria-expanded="more" @click="more = !more">
      <SlidersHorizontal :size="15" /> Bộ lọc<b v-if="active || extraActive">{{ active || "•" }}</b>
      <ChevronDown :size="15" class="filterbar__chev" />
    </button>
    <Field v-if="statusOptions?.length" label="Trạng thái">
      <Select :model-value="filters.status" :options="statusOptions" placeholder="Mọi trạng thái" @update:model-value="set({ status: $event ?? '' })" />
    </Field>
    <Field v-if="date" label="Khoảng ngày" class="sm:col-span-2">
      <DateRangePicker :from="filters.from" :to="filters.to" @update:from="set({ from: $event })" @update:to="set({ to: $event })" />
    </Field>
    <Field v-if="campaigns && toOptions(campaignQuery.data.value?.data).length" label="Chiến dịch">
      <Combobox :model-value="filters.campaign" :options="toOptions(campaignQuery.data.value?.data)" placeholder="Mọi chiến dịch" @update:model-value="set({ campaign: $event })" />
    </Field>
    <Field v-if="projects && toOptions(projectQuery.data.value?.data).length" label="Dự án">
      <Combobox :model-value="filters.project" :options="toOptions(projectQuery.data.value?.data)" placeholder="Mọi dự án" @update:model-value="set({ project: $event })" />
    </Field>
    <Field v-if="publishers && toOptions(publisherQuery.data.value?.data).length" label="Publisher">
      <Combobox :model-value="filters.publisher" :options="toOptions(publisherQuery.data.value?.data)" placeholder="Mọi Publisher" @update:model-value="set({ publisher: $event })" />
    </Field>
    <Field v-if="advertisers && toOptions(advertiserQuery.data.value?.data).length" label="Advertiser">
      <Combobox :model-value="filters.advertiser" :options="toOptions(advertiserQuery.data.value?.data)" placeholder="Mọi Advertiser" @update:model-value="set({ advertiser: $event })" />
    </Field>
    <slot />
    <div class="flex items-end">
      <Button variant="ghost" size="sm" type="button" :disabled="active === 0 && !extraActive" @click="clear(); emit('clear')">Xóa bộ lọc</Button>
    </div>
  </div>
</template>
<style scoped>
.filterbar__more { display: none; }
@media (max-width: 767px) {
  .filterbar__more { display: inline-flex; align-items: center; gap: 6px; align-self: flex-start; padding: 7px 14px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .86rem; cursor: pointer; }
  .filterbar__more b { display: inline-grid; place-items: center; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 999px; background: var(--hub-accent, #6d4aff); color: #fff; font-size: .7rem; }
  .filterbar__chev { transition: transform .2s ease; }
  .filterbar--open .filterbar__chev { transform: rotate(180deg); }
  /* everything after the search box and the button stays folded until opened */
  .filterbar:not(.filterbar--open) > .filterbar__more ~ * { display: none !important; }
}
</style>
