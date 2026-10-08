<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { h } from "vue"
import { NuxtLink } from "#components"
import { api } from "~/lib/api/client"
import { statusBadge } from "~/lib/affiliate/present"
import { formatStamp } from "~/lib/format/date"

definePageMeta({ layout: "control", middleware: ["platform"] })
type Release = { id: string; version: string; channel: string; status: string; created_at?: string | null; published_at?: string | null }
const query = useQuery({
  queryKey: ["control-releases"],
  queryFn: () => api<{ data: Release[] }>("/api/v1/control/releases"),
})
const rows = computed(() => query.data.value?.data ?? [])
const columns = [
  { accessorKey: "version", header: "Version", cell: (info: { getValue: () => unknown; row: { original: Record<string, unknown> } }) => h(NuxtLink, { to: `/control/releases/${info.row.original.id}`, class: "font-medium text-accent" }, () => String(info.getValue() ?? "")) },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "channel", header: "Kênh" },
  { accessorKey: "created_at", header: "Tạo", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
  { accessorKey: "published_at", header: "Phát hành", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
]
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="3RDVN CONTROL" title="Phiên bản" description="Mỗi dòng là một version trên một kênh. Không có updater." />
    <DataTable :rows="rows as unknown as Record<string, unknown>[]" :columns="columns" :loading="query.isPending.value" :error="query.isError.value ? 'Không tải được phiên bản.' : ''" empty-title="Chưa có phiên bản" empty-body="Tạo bản nháp ở Bản phát hành." />
  </div>
</template>
