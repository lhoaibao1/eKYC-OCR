<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { formatStamp } from "~/lib/format/date"
import { errorMessage } from "~/lib/feedback"
import { statusLabel } from "~/lib/copy"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "control", middleware: ["platform"] })
type Instance = {
  id: string
  tenant_id: string
  tenant_name: string
  license_id: string
  license_status: string
  api_license_id: string
  client_id: string
  domain: string
  current_version: string
  channel: string
  status: string
  last_seen_at?: string | null
  registered_at?: string | null
  updated_at?: string | null
}
type Policy = {
  current_version: string
  channel: string
  update_available: boolean
  latest_allowed_version?: string
  denied?: string
  release?: { version: string; release_notes: string; published_at?: string | null }
}
type UpdateRow = {
  id: string
  previous_version: string
  target_version: string
  result: string
  failure_reason: string
  rollback_result: string
  started_at?: string | null
  completed_at?: string | null
}
const resultText: Record<string, string> = {
  succeeded: "Cập nhật thành công",
  rolled_back: "Đã khôi phục phiên bản trước",
  failed: "Cập nhật thất bại",
  rollback_failed: "Cập nhật thất bại",
  running: "Đang cập nhật",
}
const deniedText: Record<string, string> = {
  instance_suspended: "Máy cài đang tạm ngưng nên không được nhận bản cập nhật.",
  instance_revoked: "Máy cài đã thu hồi nên không được nhận bản cập nhật.",
  license_blocked: "Bản quyền hiện không cho phép nhận bản cập nhật.",
}
const route = useRoute()
const client = useQueryClient()
const session = useSessionStore()
const canWrite = computed(() => session.platformRole === "owner" || session.platformRole === "operator")
const id = computed(() => String(route.params.id))
const formError = ref("")
const busy = ref(false)
const domain = ref("")
const channel = ref("PARTNER")
const channels = ["INTERNAL", "UAT", "DEMO", "PARTNER"]
const query = useQuery({
  queryKey: computed(() => ["control-instance", id.value]),
  queryFn: () => api<{ data: Instance }>(`/api/v1/control/instances/${id.value}`),
})
const policyQuery = useQuery({
  queryKey: computed(() => ["control-instance-policy", id.value]),
  queryFn: () => api<{ data: Policy }>(`/api/v1/control/instances/${id.value}/update-policy`),
})
const historyQuery = useQuery({
  queryKey: computed(() => ["control-instance-updates", id.value]),
  queryFn: () => api<{ data: UpdateRow[] }>(`/api/v1/control/instances/${id.value}/updates`),
})
const row = computed(() => query.data.value?.data)
const policy = computed(() => policyQuery.data.value?.data)
watch(row, (value) => {
  if (!value) return
  domain.value = value.domain
  channel.value = value.channel
}, { immediate: true })
async function refresh() {
  await client.invalidateQueries({ queryKey: ["control-instance", id.value] })
  await client.invalidateQueries({ queryKey: ["control-instance-policy", id.value] })
  await client.invalidateQueries({ queryKey: ["control-instances"] })
}
async function place() {
  formError.value = ""
  busy.value = true
  try {
    await api(`/api/v1/control/instances/${id.value}`, {
      method: "PUT",
      body: { domain: domain.value.trim(), channel: channel.value },
    })
    await refresh()
    toast({ tone: "success", title: "Đã cập nhật domain" })
  } catch (err) {
    formError.value = errorMessage(err, "Không đổi được domain")
    toast({ tone: "error", title: formError.value })
  } finally {
    busy.value = false
  }
}
async function move(path: "suspend" | "revoke") {
  formError.value = ""
  busy.value = true
  try {
    await api(`/api/v1/control/instances/${id.value}/${path}`, { method: "POST" })
    await refresh()
    toast({ tone: "success", title: path === "suspend" ? "Đã tạm ngưng" : "Đã thu hồi" })
  } catch (err) {
    formError.value = errorMessage(err, "Không chuyển được trạng thái")
    toast({ tone: "error", title: formError.value })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="3RDVN CONTROL" :title="row?.domain || 'Máy cài'" description="Metadata của một bản cài 3RDVN HUB. Không có dữ liệu chiến dịch hay hoa hồng." />
    <ErrorState v-if="query.isError.value" title="Không tải được máy cài." body="Bản ghi không có hoặc bạn không có quyền." />
    <template v-else-if="row">
      <section class="grid gap-3 rounded-[16px] border border-[#e6ebf1] bg-white p-4 sm:grid-cols-2">
        <p class="sm:col-span-2 break-all"><span class="text-[#64748b]">Mã máy cài</span><br />{{ row.id }}</p>
        <p><span class="text-[#64748b]">Khách hàng</span><br />{{ row.tenant_name }}</p>
        <p><span class="text-[#64748b]">Trạng thái máy cài</span><br />{{ statusLabel(row.status) }}</p>
        <p class="break-all"><span class="text-[#64748b]">Bản quyền</span><br />{{ row.license_id }}</p>
        <p><span class="text-[#64748b]">Trạng thái bản quyền</span><br />{{ statusLabel(row.license_status) }}</p>
        <p class="break-all"><span class="text-[#64748b]">API License</span><br />{{ row.client_id }}</p>
        <p class="break-all"><span class="text-[#64748b]">Mã API License</span><br />{{ row.api_license_id }}</p>
        <p><span class="text-[#64748b]">Domain</span><br />{{ row.domain }}</p>
        <p><span class="text-[#64748b]">Version</span><br />{{ row.current_version }}</p>
        <p><span class="text-[#64748b]">Kênh</span><br />{{ row.channel }}</p>
        <p><span class="text-[#64748b]">Ghi nhận lúc</span><br />{{ formatStamp(row.registered_at) || "—" }}</p>
        <p><span class="text-[#64748b]">Lần thấy</span><br />{{ formatStamp(row.last_seen_at) || "—" }}</p>
      </section>
      <section class="grid gap-3 rounded-[16px] border border-[#e6ebf1] bg-white p-4 sm:grid-cols-2">
        <p class="sm:col-span-2 text-[#64748b]">Chính sách cập nhật. Chỉ cho biết bản được phép. Không tải gói và không cài.</p>
        <p><span class="text-[#64748b]">Version hiện tại</span><br />{{ policy?.current_version || row.current_version }}</p>
        <p><span class="text-[#64748b]">Kênh</span><br />{{ policy?.channel || row.channel }}</p>
        <p><span class="text-[#64748b]">Version được phép</span><br />{{ policy?.latest_allowed_version || "—" }}</p>
        <p><span class="text-[#64748b]">Có bản cập nhật</span><br />{{ policy ? (policy.update_available ? "Có" : "Không") : "—" }}</p>
        <p v-if="policy?.release" class="sm:col-span-2 whitespace-pre-wrap"><span class="text-[#64748b]">Ghi chú bản được phép</span><br />{{ policy.release.release_notes || "—" }}</p>
        <p v-if="policy?.denied" class="sm:col-span-2">{{ deniedText[policy.denied] || "Không có bản cập nhật." }}</p>
      </section>
      <section class="grid gap-2 rounded-[16px] border border-[#e6ebf1] bg-white p-4">
        <p class="text-[#64748b]">Lịch sử cập nhật của máy này. Không có dữ liệu chiến dịch.</p>
        <p v-if="!(historyQuery.data.value?.data?.length)">Chưa có lần cập nhật.</p>
        <div v-for="item in historyQuery.data.value?.data ?? []" :key="item.id" class="grid gap-1 border-t border-[#e6ebf1] py-2 sm:grid-cols-2">
          <p>{{ item.previous_version }} → {{ item.target_version }}</p>
          <p>{{ resultText[item.result] || item.result }}</p>
          <p><span class="text-[#64748b]">Bắt đầu</span> {{ formatStamp(item.started_at) || "—" }}</p>
          <p><span class="text-[#64748b]">Xong</span> {{ formatStamp(item.completed_at) || "—" }}</p>
          <p v-if="item.failure_reason" class="sm:col-span-2 text-[#64748b]">{{ item.failure_reason }}</p>
        </div>
      </section>
      <Alert v-if="formError" tone="danger" :title="formError" />
      <form v-if="canWrite && row.status !== 'REVOKED'" class="grid gap-3 rounded-[16px] border border-[#e6ebf1] bg-white p-4" @submit.prevent="place">
        <Field label="Domain"><Input v-model="domain" /></Field>
        <Field label="Kênh"><Select v-model="channel" :options="channels.map((item) => ({ value: item, label: item }))" /></Field>
        <Button type="submit" :disabled="busy">Đổi domain</Button>
      </form>
      <div v-if="canWrite" class="flex flex-wrap gap-2">
        <Button v-if="row.status === 'ACTIVE'" type="button" variant="outline" :disabled="busy" @click="move('suspend')">Tạm ngưng</Button>
        <Button v-if="row.status === 'ACTIVE' || row.status === 'SUSPENDED'" type="button" variant="outline" :disabled="busy" @click="move('revoke')">Thu hồi</Button>
      </div>
    </template>
  </div>
</template>
