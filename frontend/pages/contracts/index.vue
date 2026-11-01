<script setup lang="ts">
import { h } from "vue"
import type { ColumnDef } from "@tanstack/vue-table"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { AlertTriangle, Download, Printer, Send } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { downloadFile } from "~/lib/download"
import { errorMessage } from "~/lib/feedback"
import { formatStamp } from "~/lib/format/date"
import { toast } from "~/stores/toast"

// Quản lý hợp đồng (owner, 2026-10-11). Nobody signs unless asked here (Yêu cầu ký → the member is told in the app,
// on Zalo and by email, and signs on the contract site). A request can be reminded or cancelled; a signed contract
// with wrong details is made again (Tạo lại HĐ, with a reason: the old one is kept as void); the company approves a
// signed contract by uploading the copy it signed with its digital signature. Party A's details are entered once.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Status = "none" | "requested" | "signed" | "approved" | "void" | "cancelled"
type Row = { publisher_id: string; name: string; code: string; number: string; status: Status; missing?: string[]; versions: number; contract_id?: string; version?: number; requested_at?: string; signed_at?: string; approved_at?: string; ip?: string; device?: string; company_signed?: boolean; close_reason?: string }
type Doc = { id: string; version: number; number: string; status: Status; requested_at: string; signed_at?: string; closed_at?: string; closed_by?: string; close_reason?: string; approved_at?: string; approved_by?: string; company_signed?: boolean; company_signer?: string; device?: string }
type PartyA = { tax_code: string; account_number: string; bank: string }
const client = useQueryClient()
// The list itself is RecordPage's (search, status, signing date, member, profile filters); only members who finished
// eKYC are listed (owner, 2026-10-11).
const partyA = useQuery({ queryKey: ["/api/v1/tenant/contracts/party-a"], queryFn: () => api<{ data: { party_a: PartyA; ready: boolean } }>("/api/v1/tenant/contracts/party-a") })
const label: Record<Status, [string, string]> = {
  none: ["Chưa yêu cầu", "mute"], requested: ["Chờ ký", "warn"], signed: ["Chờ công ty duyệt", "info"], approved: ["Đã duyệt", "ok"],
  void: ["Đã hủy", "bad"], cancelled: ["Đã hủy yêu cầu", "mute"],
}
const statusOptions = (Object.keys(label) as Status[]).map((k) => ({ value: k, label: label[k][0] }))
const isIncomplete = (r: Row) => (r.missing?.length ?? 0) > 0 && (r.status === "none" || r.status === "requested" || r.status === "cancelled" || r.status === "void")
const extra = reactive({ profile: "" })
const extraActive = computed(() => extra.profile !== "")
const extraFilter = (row: Record<string, unknown>) => !extra.profile || (extra.profile === "incomplete") === isIncomplete(row as unknown as Row)

async function act(r: Row, path: string, ok: string, body?: unknown) {
  try {
    await api(`/api/v1/tenant/contracts/${r.publisher_id}/${path}`, { method: "POST", body })
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/contracts"] })
    toast({ tone: "success", title: ok })
    return true
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thực hiện được") })
    return false
  }
}
async function request(r: Row) {
  if (!(await askConfirm({ kind: "send", title: `Gửi yêu cầu ký hợp đồng cho ${r.name}? Họ nhận thông báo trong app, Zalo và email.`, ok: "Gửi yêu cầu" }))) return
  act(r, "request", `Đã gửi yêu cầu ký cho ${r.name}`)
}
// Everyone who finished eKYC and has no contract open or signed (owner, 2026-10-14).
const askingAll = ref(false)
async function requestAll() {
  if (!(await askConfirm({ kind: "send", title: "Gửi yêu cầu ký hợp đồng cho mọi thành viên đã định danh mà chưa có hợp đồng? Mỗi người nhận thông báo trong app, Zalo và email.", ok: "Gửi tất cả" }))) return
  askingAll.value = true
  try {
    const res = await api<{ data: { requested: number } }>("/api/v1/tenant/contracts/request-all", { method: "POST" })
    toast({ tone: "success", title: res.data.requested ? `Đã gửi yêu cầu ký cho ${res.data.requested} thành viên` : "Không còn ai cần gửi" })
    setTimeout(() => client.invalidateQueries({ queryKey: ["/api/v1/tenant/contracts"] }), 3000)
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gửi được") })
  } finally {
    askingAll.value = false
  }
}
async function cancel(r: Row) {
  if (!(await askConfirm({ kind: "undo", title: `Hủy yêu cầu ký của ${r.name}?`, ok: "Hủy yêu cầu", cancel: "Giữ lại" }))) return
  act(r, "cancel", "Đã hủy yêu cầu ký")
}

// Preview any version on the page.
const preview = ref<{ id: string; title: string; sub: string } | null>(null)
const viewer = ref<{ print: (title?: string) => void } | null>(null)
const previewOpen = computed({ get: () => preview.value !== null, set: (v) => { if (!v) preview.value = null } })
function show(id: string | undefined, r: Row, version?: number, status?: Status) {
  if (!id) return
  preview.value = { id, title: `Hợp đồng ${r.number}${(version ?? 1) > 1 ? ` · lần ${version}` : ""}`, sub: `${r.name} · ${label[status ?? r.status][0]}` }
}
// PDF unless asked for Word (owner, 2026-10-20: MISA eSign signs PDF); the company-signed copy as it was uploaded.
async function download(id: string, signedCopy = false, word = false) {
  try {
    await downloadFile(`/api/v1/tenant/contract-docs/${id}/file${signedCopy ? "?signed=1" : word ? "" : "?format=pdf"}`, word ? "hop-dong.docx" : "hop-dong.pdf")
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tải được") })
  }
}

// Make again (reason required).
const redo = ref<Row | null>(null)
const redoOpen = computed({ get: () => redo.value !== null, set: (v) => { if (!v) redo.value = null } })
const reason = ref("")
async function reissue() {
  if (!redo.value || !reason.value.trim()) return toast({ tone: "error", title: "Ghi lý do tạo lại hợp đồng" })
  if (await act(redo.value, "reissue", `Đã hủy bản cũ và gửi yêu cầu ký lại cho ${redo.value.name}`, { reason: reason.value.trim() })) {
    redo.value = null
    reason.value = ""
  }
}

// Approve: upload the copy the company signed digitally.
const approving = ref<Row | null>(null)
const approveOpen = computed({ get: () => approving.value !== null, set: (v) => { if (!v) approving.value = null } })
const file = ref<File | null>(null)
const sending = ref(false)
async function approve() {
  if (!approving.value?.contract_id || !file.value) return toast({ tone: "error", title: "Chọn file đã ký số" })
  sending.value = true
  try {
    const form = new FormData()
    form.append("file", file.value)
    await api(`/api/v1/tenant/contract-docs/${approving.value.contract_id}/approve`, { method: "POST", body: form })
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/contracts"] })
    toast({ tone: "success", title: `Đã duyệt hợp đồng của ${approving.value.name}` })
    approving.value = null
    file.value = null
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không duyệt được") })
  } finally {
    sending.value = false
  }
}

// History of one member.
const history = ref<Row | null>(null)
const historyOpen = computed({ get: () => history.value !== null, set: (v) => { if (!v) history.value = null } })
const docs = useQuery({
  queryKey: computed(() => ["/api/v1/tenant/contracts/history", history.value?.publisher_id]),
  queryFn: () => api<{ data: Doc[] }>(`/api/v1/tenant/contracts/${history.value?.publisher_id}/history`),
  enabled: computed(() => history.value !== null),
})

const link = (text: string, onClick: () => void, tone = "") => h("button", { type: "button", class: `ct-act ${tone}`, onClick }, text)
const columns = [
  { accessorKey: "number", header: "Số hợp đồng", cell: (i: { row: { original: Row } }) => h("b", [i.row.original.number || "—", (i.row.original.version ?? 1) > 1 ? h("span", { class: "ct-ver" }, ` · lần ${i.row.original.version}`) : null]) },
  { accessorKey: "name", header: "Thành viên" },
  { accessorKey: "code", header: "Mã", cell: (i: { getValue: () => unknown }) => String(i.getValue() || "—") },
  {
    accessorKey: "status", header: "Trạng thái",
    cell: (i: { row: { original: Row } }) => {
      const r = i.row.original
      return h("span", { class: "flex flex-wrap gap-1" }, [
        h("span", { class: `ct-pill ct-pill--${label[r.status][1]}` }, label[r.status][0]),
        isIncomplete(r) ? h("span", { class: "ct-pill ct-pill--bad", title: `Thiếu: ${r.missing?.join(", ")}` }, "Thiếu hồ sơ") : null,
      ])
    },
  },
  { id: "missing", header: "Còn thiếu", accessorFn: (r: Row) => (isIncomplete(r) ? (r.missing ?? []).join(", ") : "") || "—" },
  { accessorKey: "signed_at", header: "Bên B ký", cell: (i: { getValue: () => unknown }) => (i.getValue() ? formatStamp(i.getValue()) : "—") },
  { accessorKey: "approved_at", header: "Công ty duyệt", cell: (i: { getValue: () => unknown }) => (i.getValue() ? formatStamp(i.getValue()) : "—") },
  {
    id: "actions", header: "",
    cell: (i: { row: { original: Row } }) => {
      const r = i.row.original
      const out = []
      if (r.contract_id) out.push(link("Xem", () => show(r.contract_id, r, r.version)))
      if (r.contract_id && (r.status === "signed" || r.status === "approved")) out.push(link("Tải", () => download(r.contract_id as string)))
      if (r.status === "none" || r.status === "cancelled" || r.status === "void") out.push(link("Yêu cầu ký", () => request(r)))
      if (r.status === "requested") out.push(link("Nhắc lại", () => act(r, "remind", `Đã nhắc ${r.name}`)), link("Hủy yêu cầu", () => cancel(r), "ct-act--bad"))
      if (r.status === "signed") out.push(link("Duyệt", () => { approving.value = r }))
      if (r.status === "approved" && r.company_signed && r.contract_id) out.push(link("Tải bản đã duyệt", () => download(r.contract_id as string, true)))
      if (r.status === "signed" || r.status === "approved") out.push(link("Tạo lại HĐ", () => { redo.value = r; reason.value = "" }, "ct-act--bad"))
      if (r.versions > 0) out.push(link(`Lịch sử (${r.versions})`, () => { history.value = r }))
      return h("span", { class: "flex flex-wrap gap-x-3 gap-y-1" }, out)
    },
  },
]

// Party A, entered once.
const a = reactive<PartyA>({ tax_code: "", account_number: "", bank: "" })
watch(() => partyA.data.value?.data.party_a, (v) => { if (v) Object.assign(a, v) }, { immediate: true })
const aDirty = computed(() => { const v = partyA.data.value?.data.party_a; return !!v && (v.tax_code !== a.tax_code || v.account_number !== a.account_number || v.bank !== a.bank) })
const savingA = ref(false)
async function saveA() {
  savingA.value = true
  try {
    await api("/api/v1/tenant/contracts/party-a", { method: "PUT", body: a })
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/contracts/party-a"] })
    toast({ tone: "success", title: "Đã lưu thông tin Bên A" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    savingA.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
  <RecordPage title="Hợp đồng" module="publishers" path="/api/v1/tenant/contracts" :columns="(columns as unknown as ColumnDef<Record<string, unknown>, unknown>[])" description="Thành viên đã định danh (eKYC). Chỉ người được bấm Yêu cầu ký mới nhận thông báo và ký được (ở trang ký riêng, OTP email). Thành viên ký xong thì HUB tự ký điện tử Bên A (Lương Hoài Bão) và duyệt ngay, rồi báo cho thành viên." search :status-options="statusOptions" date-field="signed_at" publishers :extra-filter="extraFilter" :extra-active="extraActive" table-key="contracts" @clear-filters="extra.profile = ''">
    <template #actions>
      <!-- Party A signs by itself now (contract_auto.go, 2026-10-20): no batch download / upload of company-signed files. -->
      <Button type="button" :disabled="askingAll" @click="requestAll"><Send :size="15" /> Yêu cầu ký tất cả đã định danh</Button>
    </template>
    <template #before>
      <div v-if="partyA.data.value && !partyA.data.value.data.ready" class="ct-alert">
        <AlertTriangle :size="20" />
        <span><b>Bên A chưa đủ thông tin</b> (mã số thuế, số tài khoản, ngân hàng). Các ô này đang để trống trong hợp đồng; nhập bên dưới là mọi hợp đồng hiện theo.</span>
      </div>
      <Card class="ct-a">
        <b class="ct-a__title">Thông tin Bên A · 3RDVN TECHNOLOGY COMPANY</b>
        <form class="ct-a__form" @submit.prevent="saveA">
          <Field label="Mã số thuế"><Input v-model="a.tax_code" maxlength="20" placeholder="Chưa có" /></Field>
          <Field label="Số tài khoản"><Input v-model="a.account_number" maxlength="30" placeholder="Chưa có" /></Field>
          <Field label="Ngân hàng, chi nhánh"><Input v-model="a.bank" maxlength="120" placeholder="VD: Vietcombank - CN Đà Nẵng" /></Field>
          <Button type="submit" :disabled="savingA || !aDirty">Lưu</Button>
        </form>
      </Card>
    </template>
    <template #filters>
      <Field label="Hồ sơ"><Select v-model="extra.profile" :options="[{ value: '', label: 'Mọi hồ sơ' }, { value: 'complete', label: 'Đủ thông tin' }, { value: 'incomplete', label: 'Thiếu thông tin' }]" placeholder="Mọi hồ sơ" /></Field>
    </template>
  </RecordPage>

    <FormDialog v-model:open="previewOpen" size="lg" :title="preview?.title ?? 'Hợp đồng'" :description="preview?.sub">
      <div v-if="preview" class="ct-view">
        <ContractViewer ref="viewer" :src="`/api/v1/tenant/contract-docs/${preview.id}/file?view=1`" :version="preview.id" />
      </div>
      <div v-if="preview" class="ct-view-foot">
        <Button type="button" variant="outline" @click="viewer?.print(preview.title.replace(/[^\w-]+/g, '-'))"><Printer :size="15" /> In / Lưu PDF</Button>
        <Button type="button" @click="download(preview.id)"><Download :size="15" /> Tải PDF</Button>
        <Button type="button" variant="outline" @click="download(preview.id, false, true)"><Download :size="15" /> Tải .docx</Button>
      </div>
    </FormDialog>

    <FormDialog v-model:open="redoOpen" title="Tạo lại hợp đồng" :description="redo ? `${redo.name} · ${redo.number}` : ''" :dirty="reason.length > 0">
      <form class="ct-form" @submit.prevent="reissue">
        <p class="ct-hint">Bản đang hiệu lực chuyển sang <b>Đã hủy</b> (vẫn lưu, xem được trong Lịch sử). Thành viên nhận yêu cầu ký bản mới; nếu thông tin sai, họ sửa hồ sơ trước khi ký.</p>
        <Field label="Lý do (bắt buộc)"><Textarea v-model="reason" rows="3" maxlength="300" placeholder="VD: Sai số tài khoản ngân hàng" /></Field>
        <Button type="submit" variant="destructive">Hủy bản cũ & gửi yêu cầu ký lại</Button>
      </form>
    </FormDialog>

    <FormDialog v-model:open="approveOpen" title="Duyệt hợp đồng" :description="approving ? `${approving.name} · ${approving.number}` : ''" :dirty="!!file">
      <form class="ct-form" @submit.prevent="approve">
        <ol class="ct-steps">
          <li><button type="button" class="ct-act" @click="approving?.contract_id && download(approving.contract_id)">Tải bản thành viên đã ký (PDF)</button></li>
          <li>Bình thường HUB tự ký Bên A và duyệt ngay khi thành viên ký. Chỉ dùng cách dưới khi muốn ký số thủ công.</li>
          <li>Ký số bằng token của công ty: <b>trên Mac</b> bấm Xem → <b>In / Lưu PDF</b> rồi ký file PDF bằng phần mềm của nhà cung cấp chữ ký số (VNPT-CA, Viettel-CA…); <b>trên Windows</b> có thể ký thẳng file Word: Tệp → Thông tin → Bảo vệ tài liệu → Thêm chữ ký số.</li>
          <li>Tải file đã ký lên đây. Hệ thống kiểm tra file có chữ ký số rồi chuyển hợp đồng sang <b>Đã duyệt</b> và báo cho thành viên.</li>
        </ol>
        <input type="file" accept=".pdf,.docx" class="ct-file" @change="file = (($event.target as HTMLInputElement).files?.[0]) ?? null" />
        <Button type="submit" :disabled="sending || !file">Duyệt hợp đồng</Button>
      </form>
    </FormDialog>


    <FormDialog v-model:open="historyOpen" title="Lịch sử hợp đồng" :description="history?.name">
      <div class="ct-hist">
        <div v-for="d in docs.data.value?.data ?? []" :key="d.id" class="ct-hist__item" :class="`ct-hist__item--${label[d.status][1]}`">
          <b>Lần {{ d.version }} · {{ label[d.status][0] }}</b>
          <small>Yêu cầu {{ formatStamp(d.requested_at) }}<template v-if="d.signed_at"> · ký {{ formatStamp(d.signed_at) }}</template><template v-if="d.approved_at"> · duyệt {{ formatStamp(d.approved_at) }}{{ d.company_signer ? ` (${d.company_signer})` : "" }}</template></small>
          <small v-if="d.closed_at">{{ d.status === "void" ? "Hủy" : "Hủy yêu cầu" }} {{ formatStamp(d.closed_at) }}{{ d.closed_by ? ` bởi ${d.closed_by}` : "" }}<template v-if="d.close_reason"> · Lý do: <i>{{ d.close_reason }}</i></template></small>
          <span class="flex gap-3">
            <button v-if="history" type="button" class="ct-act" @click="show(d.id, history, d.version, d.status)">Xem</button>
            <button type="button" class="ct-act" @click="download(d.id)">Tải</button>
            <button v-if="d.company_signed" type="button" class="ct-act" @click="download(d.id, true)">Bản đã duyệt</button>
          </span>
        </div>
      </div>
    </FormDialog>
  </div>
</template>
<style scoped>
.ct-alert { display: flex; gap: 10px; align-items: flex-start; padding: 14px 16px; border-radius: 16px; background: #fff4df; color: #b26a00; font-size: .85rem; line-height: 1.45; }
.ct-alert :deep(svg) { flex-shrink: 0; }
.ct-a { padding: 16px 18px; display: grid; gap: 10px; }
.ct-a__title { font-size: .95rem; }
.ct-a__form { display: grid; grid-template-columns: 1fr 1fr 1.4fr auto; gap: 12px; align-items: end; }
@media (max-width: 900px) { .ct-a__form { grid-template-columns: 1fr; } }
:deep(.ct-pill) { display: inline-flex; align-items: center; height: 24px; padding: 0 10px; border-radius: 999px; font-size: .75rem; font-weight: 700; white-space: nowrap; }
:deep(.ct-pill--warn) { background: #fff4df; color: #b26a00; }
:deep(.ct-pill--bad) { background: #fdecef; color: #c23b4e; }
:deep(.ct-pill--ok) { background: #e6f6ef; color: #0f8a5f; }
:deep(.ct-pill--info) { background: #f0ecff; color: #6d4aff; }
:deep(.ct-pill--mute) { background: #f3f2f8; color: #6b6880; }
:deep(.ct-ver) { color: #6d4aff; font-weight: 600; }
:deep(.ct-act) { border: 0; background: none; padding: 0; font: inherit; font-size: .85rem; font-weight: 700; color: var(--hub-accent, #6d4aff); cursor: pointer; white-space: nowrap; }
:deep(.ct-act--bad) { color: #c23b4e; }
.ct-view { max-height: min(calc(85dvh - 200px), calc(44rem - 200px)); overflow: auto; }
.ct-view-foot { position: relative; z-index: 2; display: flex; justify-content: flex-end; gap: 8px; margin-top: 10px; padding: 10px 0 2px; }
.ct-view { position: relative; z-index: 1; isolation: isolate; }
.ct-form { display: grid; gap: 12px; }
.ct-hint { margin: 0; font-size: .85rem; color: var(--hub-muted, #6b6880); line-height: 1.5; }
.ct-steps { margin: 0; padding-left: 20px; display: grid; gap: 8px; font-size: .85rem; line-height: 1.5; }
.ct-file { font: inherit; font-size: .85rem; }
.ct-hist { display: grid; gap: 10px; }
.ct-hist__item { display: grid; gap: 4px; padding: 12px 14px; border-radius: 14px; background: #f6f5fb; }
.ct-hist__item small { font-size: .8rem; color: var(--hub-muted, #6b6880); }
.ct-hist__item--ok { background: #e6f6ef; }
.ct-hist__item--warn { background: #fff8eb; }
</style>
