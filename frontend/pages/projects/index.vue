<script setup lang="ts">
import { h } from "vue"
import { NuxtLink } from "#components"
import { statusBadge } from "~/lib/affiliate/present"
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import CampaignSetupDialog from "~/components/campaign/CampaignSetupDialog.vue"

// A project and its campaign are one thing to the owner: "Tạo" makes both, the row opens the project's set-up page.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { can } = useAccess()
const open = ref(false)
const names = useNetworkNames()
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/campaigns") })
const codeOf = (projectId: unknown) => (campaigns.data.value?.data ?? []).filter((c) => c.project_id === projectId).map((c) => String(c.slug ?? "")).filter(Boolean).join(", ")
const columns = computed(() => [
  { accessorKey: "name", header: "Dự án", cell: (info: { getValue: () => unknown; row: { original: Record<string, unknown> } }) => h(NuxtLink, { to: projectPath(info.row.original.id, campaigns.data.value?.data), class: "font-medium text-accent" }, () => String(info.getValue() ?? "")) },
  { id: "code", header: "Mã chiến dịch", accessorFn: (row: Record<string, unknown>) => codeOf(row.id), cell: (info: { getValue: () => unknown }) => h("code", { class: "font-semibold" }, String(info.getValue() || "—")) },
  { id: "advertiser", header: "Advertiser", accessorFn: (row: Record<string, unknown>) => names.advertiser(row.advertiser_id) },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
])
</script>
<template>
  <RecordPage title="Dự án" module="projects" path="/api/v1/projects" :columns="columns" description="Mỗi dự án là một chiến dịch với đối tác. Mở dự án để sửa, cấu hình postback và macro." search advertisers>
    <template #actions>
      <CampaignSetupDialog v-if="can('campaigns.manage')" v-model:open="open">
        <template #trigger><Button type="button">Tạo dự án / chiến dịch</Button></template>
      </CampaignSetupDialog>
    </template>
  </RecordPage>
</template>
