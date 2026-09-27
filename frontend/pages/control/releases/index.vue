<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { h } from "vue"
import { NuxtLink } from "#components"
import { api } from "~/lib/api/client"
import { statusBadge } from "~/lib/affiliate/present"
import { formatStamp } from "~/lib/format/date"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "control", middleware: ["platform"] })
type Release = { id: string; version: string; channel: string; status: string; created_at?: string | null; published_at?: string | null }
const client = useQueryClient()
const session = useSessionStore()
const canWrite = computed(() => session.platformRole === "owner" || session.platformRole === "operator")
const open = ref(false)
const formError = ref("")
const version = ref("")
const channel = ref("INTERNAL")
const notes = ref("")
const compatibility = ref("")
const modules = ref("")
const busy = ref(false)
const channels = ["INTERNAL", "UAT", "DEMO", "PARTNER"]
function moduleList(raw: string) {
  return raw.split(",").map((item) => item.trim()).filter(Boolean)
}
const query = useQuery({
  queryKey: ["control-releases"],
  queryFn: () => api<{ data: Release[] }>("/api/v1/control/releases"),
})
const rows = computed(() => query.data.value?.data ?? [])
const columns = [
  { accessorKey: "version", header: "Version", cell: (info: { getValue: () => unknown; row: { original: Record<string, unknown> } }) => h(NuxtLink, { to: `/control/releases/${info.row.original.id}`, class: "font-medium text-accent" }, () => String(info.getValue() ?? "")) },
  { accessorKey: "channel", header: "Kênh" },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "created_at", header: "Tạo", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
  { accessorKey: "published_at", header: "Phát hành", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
]
async function create() {
  formError.value = ""
  busy.value = true
  try {
    await api("/api/v1/control/releases", {
      method: "POST",
      body: { version: version.value.trim(), channel: channel.value, release_notes: notes.value, compatibility: compatibility.value, required_modules: moduleList(modules.value) },
    })
    await client.invalidateQueries({ queryKey: ["control-releases"] })
    toast({ tone: "success", title: "Đã tạo bản nháp" })
    version.value = ""
    notes.value = ""
    compatibility.value = ""
    modules.value = ""
    open.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được bản phát hành")
    toast({ tone: "error", title: formError.value })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <PageHeader eyebrow="3RDVN CONTROL" title="Bản phát hành" description="Sổ phát hành của 3RDVN HUB. Chưa tải gói và chưa cập nhật máy khách." />
      <FormDialog v-if="canWrite" v-model:open="open" title="Bản nháp" :dirty="version.trim() !== '' || notes.trim() !== ''">
        <template #trigger><Button type="button">Tạo</Button></template>
        <form class="grid gap-3" @submit.prevent="create">
          <Field label="Version"><Input v-model="version" placeholder="1.3.0-rc.1" /></Field>
          <Field label="Kênh"><Select v-model="channel" :options="channels.map((item) => ({ value: item, label: item }))" /></Field>
          <Field label="Ghi chú"><Textarea v-model="notes" /></Field>
          <Field label="Tương thích"><Textarea v-model="compatibility" /></Field>
          <Field label="Module bắt buộc"><Input v-model="modules" placeholder="fraud, payments" /></Field>
          <Alert v-if="formError" tone="danger" :title="formError" />
          <Button type="submit" :disabled="busy">Tạo</Button>
        </form>
      </FormDialog>
    </div>
    <DataTable :rows="rows as unknown as Record<string, unknown>[]" :columns="columns" :loading="query.isPending.value" :error="query.isError.value ? 'Không tải được bản phát hành.' : ''" empty-title="Chưa có bản phát hành" empty-body="Tạo bản nháp. Đối tác chưa nhận gì cho đến khi xuất bản kênh PARTNER." />
  </div>
</template>
