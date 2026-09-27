<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { statusBadge, statusLabel } from "~/lib/affiliate/present"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const campaigns = useQuery({
  queryKey: ["/api/v1/campaigns"],
  queryFn: () => api<{ data: { id: string; name: string; status: string }[] }>("/api/v1/campaigns"),
})
const selected = ref("")
watch(
  () => campaigns.data.value?.data,
  (rows) => {
    if (!selected.value && rows?.[0]) selected.value = rows[0].id
  },
  { immediate: true },
)
const events = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", selected.value, "postbacks"]),
  enabled: computed(() => Boolean(selected.value)),
  queryFn: () => api<{ data: { id: string; result: string; error: string }[] }>(`/api/v1/campaigns/${selected.value}/postbacks`),
})
const rows = computed(() => events.data.value?.data ?? [])
const accepted = computed(() => rows.value.filter((row) => row.result === "accepted").length)
const failed = computed(() => rows.value.filter((row) => row.result !== "accepted").length)
const last = computed(() => rows.value[0])
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Postback" title="Postback nhận vào" description="Nhà quảng cáo gửi kết quả đơn vào token của chiến dịch. Đã nhận và không nhận được giữ riêng. Token chỉ hiện một lần khi tạo chiến dịch và không liệt kê lại. Thời điểm, độ trễ và mã đơn không có trong sự kiện đã lưu, nên không bịa thêm." />
    <Card class="p-4 text-sm">
      <p class="text-[11px] font-medium text-muted">Đường nhận</p>
      <code class="mt-1 block break-all text-[13px]">/api/v1/postbacks/{token}?external_order_id=&status=&sale_amount=</code>
      <p class="mt-2 text-muted">GET hoặc POST. Một lần gọi thật sẽ tạo hoặc cập nhật chuyển đổi. Chỉ dùng công cụ kiểm tra với token bạn còn giữ.</p>
    </Card>
    <div class="grid gap-3 lg:grid-cols-[16rem_1fr]">
      <Card class="grid gap-2 p-4">
        <p class="text-xs font-medium text-muted">Chiến dịch</p>
        <Select v-model="selected" :options="(campaigns.data.value?.data ?? []).map((row) => ({ label: row.name, value: row.id }))" placeholder="Chọn chiến dịch" />
        <p class="text-xs text-muted">Token bí mật chỉ hiện một lần khi tạo chiến dịch. Không liệt kê lại.</p>
      </Card>
      <div class="grid gap-2 sm:grid-cols-3">
        <KpiCard label="Đã nhận" :value="events.isPending.value ? '…' : String(accepted)" />
        <KpiCard label="Không nhận" :value="events.isPending.value ? '…' : String(failed)" hint="Từ chối hoặc xung đột" />
        <KpiCard label="Kết quả gần nhất" :value="last?.result ? statusLabel(last.result) : '—'" :hint="last?.error ? statusLabel(last.error) : 'Không có nội dung lỗi'" />
      </div>
    </div>
    <DataTable
      :rows="rows"
      :columns="[
        { accessorKey: 'result', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) },
        { accessorKey: 'error', header: 'Phản hồi' },
      ]"
      :loading="events.isPending.value"
      :error="events.isError.value ? 'Không tải được sự kiện Postback.' : ''"
      empty-title="Chưa có sự kiện Postback"
      empty-body="Chiến dịch này chưa nhận Postback."
    />
    <Card class="p-4 text-sm">
      Dùng <NuxtLink class="text-accent" to="/app/tools/postback-tester">Kiểm tra Postback</NuxtLink> để gửi một yêu cầu thật bằng token bạn còn giữ.
    </Card>
  </div>
</template>
