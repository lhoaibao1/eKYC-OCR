<script setup lang="ts">
import { formatStamp } from "~/lib/format/date"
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
const failed = computed(() => rows.value.filter((row) => row.result !== "accepted" && row.result !== "test").length)
// The order rules answer in English; say what they mean (owner, 2026-10-08: "postback toàn error").
const reasons: [RegExp, string][] = [
  [/^invalid postback payload$/i, "Thiếu mã đơn hoặc trạng thái đọc được"],
  [/illegal status transition/i, "Đơn đã chốt, không đổi sang trạng thái này được"],
  [/not approved for this campaign/i, "Thành viên chưa được duyệt vào chiến dịch"],
  [/publisher is not approved/i, "Thành viên đã bị khóa"],
  [/financial conflict|approved financials/i, "Đơn đã duyệt, số tiền đối tác gửi khác số đã chốt"],
  [/campaign is not accepting/i, "Chiến dịch đang tạm dừng hoặc đã kết thúc"],
  [/click does not belong/i, "Mã click không thuộc chiến dịch này"],
  [/cap reached/i, "Chiến dịch đã đủ số đơn tối đa"],
]
const reason = (v: unknown) => {
  const text = String(v ?? "")
  if (!text) return "—"
  return reasons.find(([re]) => re.test(text))?.[1] ?? text
}
const last = computed(() => rows.value[0])
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Postback" title="Postback nhận vào" description="Advertiser gửi kết quả đơn vào token của chiến dịch. Đã nhận và không nhận được giữ riêng. Token chỉ hiện một lần khi tạo chiến dịch và không liệt kê lại. Lượt mở link mẫu (giá trị còn dạng {…}) được ghi là Thử link mẫu, không tính là lỗi." />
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
    <DataTable table-key="postback"
      :rows="rows"
      :columns="[
        { accessorKey: 'created_at', header: 'Thời gian', cell: (info) => formatStamp(info.getValue()) },
        { accessorKey: 'result', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) },
        { accessorKey: 'error', header: 'Phản hồi', cell: (info) => reason(info.getValue()) },
      ]"
      :loading="events.isPending.value"
      :error="events.isError.value ? 'Không tải được sự kiện Postback.' : ''"
      empty-title="Chưa có sự kiện Postback"
      empty-body="Chiến dịch này chưa nhận Postback."
    />
    <Card class="p-4 text-sm">
      Dùng <NuxtLink class="text-accent" to="/tools/postback-tester">Kiểm tra Postback</NuxtLink> để gửi một yêu cầu thật bằng token bạn còn giữ.
    </Card>
  </div>
</template>
