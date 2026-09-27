<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api, ApiError } from "~/lib/api/client"
import { formatStamp } from "~/lib/format/date"
import { errorMessage } from "~/lib/feedback"
import { statusLabel } from "~/lib/copy"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "control", middleware: ["platform"] })
type Release = {
  id: string
  product: string
  version: string
  channel: string
  status: string
  release_notes: string
  compatibility: string
  created_email: string
  approved_email: string
  published_email: string
  created_by: string
  approved_by: string
  published_by: string
  created_at?: string | null
  approved_at?: string | null
  published_at?: string | null
  retired_at?: string | null
  required_modules?: string[]
}
type Artifact = {
  id: string
  filename: string
  size_bytes: number
  checksum_algorithm: string
  checksum: string
  signature_algorithm?: string
  signature_key_id?: string
  checksum_verified?: boolean
  signature_verified?: boolean
  created_at?: string | null
}
const route = useRoute()
const client = useQueryClient()
const session = useSessionStore()
const canWrite = computed(() => session.platformRole === "owner" || session.platformRole === "operator")
const id = computed(() => String(route.params.id))
const formError = ref("")
const busy = ref(false)
const version = ref("")
const channel = ref("INTERNAL")
const notes = ref("")
const compatibility = ref("")
const modules = ref("")
const channels = ["INTERNAL", "UAT", "DEMO", "PARTNER"]
const query = useQuery({
  queryKey: computed(() => ["control-release", id.value]),
  queryFn: () => api<{ data: Release }>(`/api/v1/control/releases/${id.value}`),
})
const artifactQuery = useQuery({
  queryKey: computed(() => ["control-release-artifact", id.value]),
  queryFn: () => api<{ data: Artifact }>(`/api/v1/control/releases/${id.value}/artifact`),
  retry: false,
})
const artifact = computed(() => artifactQuery.data.value?.data)
const artifactMissing = computed(() => artifactQuery.error.value instanceof ApiError && artifactQuery.error.value.status === 404)
const row = computed(() => query.data.value?.data)
watch(row, (value) => {
  if (!value) return
  version.value = value.version
  channel.value = value.channel
  notes.value = value.release_notes
  compatibility.value = value.compatibility
  modules.value = (value.required_modules ?? []).join(", ")
}, { immediate: true })
function who(email: string, userID: string) {
  return email || userID || "—"
}
async function save() {
  formError.value = ""
  busy.value = true
  try {
    await api(`/api/v1/control/releases/${id.value}`, {
      method: "PUT",
      body: { version: version.value.trim(), channel: channel.value, release_notes: notes.value, compatibility: compatibility.value, required_modules: modules.value.split(",").map((item) => item.trim()).filter(Boolean) },
    })
    await refresh()
    toast({ tone: "success", title: "Đã lưu bản nháp" })
  } catch (err) {
    formError.value = errorMessage(err, "Không lưu được bản nháp")
    toast({ tone: "error", title: formError.value })
  } finally {
    busy.value = false
  }
}
async function move(path: string) {
  formError.value = ""
  busy.value = true
  try {
    await api(`/api/v1/control/releases/${id.value}/${path}`, { method: "POST" })
    await refresh()
    toast({ tone: "success", title: "Đã chuyển trạng thái" })
  } catch (err) {
    formError.value = errorMessage(err, "Không chuyển được trạng thái")
    toast({ tone: "error", title: formError.value })
  } finally {
    busy.value = false
  }
}
async function refresh() {
  await client.invalidateQueries({ queryKey: ["control-release", id.value] })
  await client.invalidateQueries({ queryKey: ["control-release-artifact", id.value] })
  await client.invalidateQueries({ queryKey: ["control-releases"] })
}
async function upload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ""
  if (!file) return
  formError.value = ""
  busy.value = true
  try {
    const body = new FormData()
    body.append("file", file)
    const res = await fetch(`/api/v1/control/releases/${id.value}/artifact`, { method: "POST", credentials: "include", body })
    const payload = await res.json().catch(() => ({}))
    if (!res.ok) throw new ApiError(res.status, payload.error?.code ?? "error", payload.error?.message ?? "Không gắn được gói")
    await refresh()
    toast({ tone: "success", title: "Đã gắn gói" })
  } catch (err) {
    formError.value = errorMessage(err, "Không gắn được gói")
    toast({ tone: "error", title: formError.value })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="3RDVN CONTROL" :title="row?.version || 'Bản phát hành'" description="3RDVN HUB. Máy khách không thấy màn này." />
    <ErrorState v-if="query.isError.value" title="Không tải được bản phát hành." body="Bản ghi không có hoặc bạn không có quyền." />
    <template v-else-if="row">
      <section class="grid gap-3 rounded-[16px] border border-[#e6ebf1] bg-white p-4 sm:grid-cols-2">
        <p><span class="text-[#64748b]">Sản phẩm</span><br />{{ row.product }}</p>
        <p><span class="text-[#64748b]">Kênh</span><br />{{ row.channel }}</p>
        <p><span class="text-[#64748b]">Trạng thái</span><br />{{ statusLabel(row.status) }}</p>
        <p><span class="text-[#64748b]">Tạo bởi</span><br />{{ who(row.created_email, row.created_by) }}</p>
        <p><span class="text-[#64748b]">Duyệt bởi</span><br />{{ who(row.approved_email, row.approved_by) }}</p>
        <p><span class="text-[#64748b]">Phát hành bởi</span><br />{{ who(row.published_email, row.published_by) }}</p>
        <p><span class="text-[#64748b]">Tạo lúc</span><br />{{ formatStamp(row.created_at) || "—" }}</p>
        <p><span class="text-[#64748b]">Duyệt lúc</span><br />{{ formatStamp(row.approved_at) || "—" }}</p>
        <p><span class="text-[#64748b]">Phát hành lúc</span><br />{{ formatStamp(row.published_at) || "—" }}</p>
        <p><span class="text-[#64748b]">Rút lúc</span><br />{{ formatStamp(row.retired_at) || "—" }}</p>
        <p class="sm:col-span-2 whitespace-pre-wrap"><span class="text-[#64748b]">Ghi chú</span><br />{{ row.release_notes || "—" }}</p>
        <p class="sm:col-span-2 whitespace-pre-wrap"><span class="text-[#64748b]">Tương thích</span><br />{{ row.compatibility || "—" }}</p>
        <p class="sm:col-span-2"><span class="text-[#64748b]">Module bắt buộc</span><br />{{ (row.required_modules ?? []).join(", ") || "—" }}</p>
      </section>
      <section class="grid gap-3 rounded-[16px] border border-[#e6ebf1] bg-white p-4">
        <p class="text-[#64748b]">Gói phát hành. Không có nút thay thế. Đổi nội dung thì tạo version mới.</p>
        <template v-if="artifact">
          <p><span class="text-[#64748b]">Tên file</span><br />{{ artifact.filename }}</p>
          <p><span class="text-[#64748b]">Dung lượng</span><br />{{ artifact.size_bytes }} byte</p>
          <p class="break-all"><span class="text-[#64748b]">Checksum</span><br />{{ artifact.checksum_algorithm }} {{ artifact.checksum }}</p>
          <p><span class="text-[#64748b]">Đối soát checksum</span><br />{{ artifact.checksum_verified ? "Đã xác minh" : "Chưa xác minh" }}</p>
          <p><span class="text-[#64748b]">Chữ ký</span><br />{{ artifact.signature_algorithm || "—" }} · {{ artifact.signature_key_id || "—" }}</p>
          <p><span class="text-[#64748b]">Đối soát chữ ký</span><br />{{ artifact.signature_verified ? "Đã xác minh" : "Chưa xác minh" }}</p>
          <p class="text-sm text-[#64748b]">Khóa ký riêng không hiển thị.</p>
          <p><span class="text-[#64748b]">Tạo lúc</span><br />{{ formatStamp(artifact.created_at) || "—" }}</p>
        </template>
        <p v-else-if="artifactMissing">Chưa có gói.</p>
        <label v-if="canWrite && artifactMissing && row.status !== 'RETIRED'" class="text-sm text-[#334155]">
          Gắn gói .tar.gz
          <input class="mt-1 block" type="file" accept=".gz,.tgz,application/gzip" :disabled="busy" @change="upload" />
        </label>
      </section>
      <Alert v-if="formError" tone="danger" :title="formError" />
      <form v-if="canWrite && row.status === 'DRAFT'" class="grid gap-3 rounded-[16px] border border-[#e6ebf1] bg-white p-4" @submit.prevent="save">
        <Field label="Version"><Input v-model="version" /></Field>
        <Field label="Kênh"><Select v-model="channel" :options="channels.map((item) => ({ value: item, label: item }))" /></Field>
        <Field label="Ghi chú"><Textarea v-model="notes" /></Field>
        <Field label="Tương thích"><Textarea v-model="compatibility" /></Field>
        <Field label="Module bắt buộc"><Input v-model="modules" placeholder="fraud" /></Field>
        <Button type="submit" :disabled="busy">Lưu nháp</Button>
      </form>
      <div v-if="canWrite" class="flex flex-wrap gap-2">
        <Button v-if="row.status === 'DRAFT'" type="button" :disabled="busy" @click="move('candidate')">Chuyển sang Candidate</Button>
        <Button v-if="row.status === 'CANDIDATE'" type="button" :disabled="busy" @click="move('approve')">Duyệt</Button>
        <Button v-if="row.status === 'APPROVED'" type="button" :disabled="busy" @click="move('publish')">Phát hành</Button>
        <Button v-if="row.status === 'PUBLISHED'" type="button" variant="outline" :disabled="busy" @click="move('retire')">Rút</Button>
      </div>
      <p v-if="row.channel === 'PARTNER' && row.status !== 'PUBLISHED'" class="text-sm text-[#334155]">Kênh PARTNER chưa xuất bản. MANUAL RELEASE APPROVAL REQUIRED. Không tự phát hành.</p>
    </template>
  </div>
</template>
