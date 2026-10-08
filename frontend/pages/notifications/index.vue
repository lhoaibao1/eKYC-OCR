<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { formatStamp } from "~/lib/format/date"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Note = { id: string; title: string; body: string; created_at?: string; read_at?: string | null }
const client = useQueryClient()
const query = useQuery({
  queryKey: ["/api/v1/tenant/notifications"],
  queryFn: () => api<{ data: Note[] }>("/api/v1/tenant/notifications"),
})
const rows = computed(() =>
  (query.data.value?.data ?? []).map((row) => ({
    title: row.title,
    body: row.body,
    created_at: formatStamp(row.created_at),
    read: row.read_at ? "Đã đọc" : "Chưa đọc",
  })),
)
const columns = [
  { accessorKey: "title", header: "Tiêu đề" },
  { accessorKey: "body", header: "Nội dung" },
  { accessorKey: "created_at", header: "Tạo lúc" },
  { accessorKey: "read", header: "Trạng thái" },
]
async function mark(id: string) {
  await api(`/api/v1/tenant/notifications/${id}/read`, { method: "POST" })
  await client.invalidateQueries({ queryKey: ["/api/v1/tenant/notifications"] })
}
</script>
<template>
  <div class="grid gap-4">
    <div class="nova-pagehead">
    <PageHeader eyebrow="Thông báo" title="Thông báo" description="Chỉ trong ứng dụng. Chưa gửi email." />
    </div>
    <ErrorState v-if="query.isError.value" title="Không tải được thông báo." body="Giấy phép hoặc quyền không cho xem danh sách này." />
    <template v-else>
      <div class="flex flex-wrap gap-2">
        <Button
          v-for="note in query.data.value?.data ?? []"
          :key="note.id"
          variant="outline"
          size="sm"
          type="button"
          :disabled="Boolean(note.read_at)"
          @click="mark(note.id)"
        >
          {{ note.read_at ? note.title : `Đánh dấu đã đọc: ${note.title}` }}
        </Button>
      </div>
      <DataTable table-key="notifications" :rows="rows as unknown as Record<string, unknown>[]" :columns="columns" :loading="query.isPending.value" empty-title="Chưa có thông báo" empty-body="Chưa có thông báo nào gửi tới doanh nghiệp này." />
    </template>
  </div>
</template>
