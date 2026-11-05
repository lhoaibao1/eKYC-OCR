<script setup lang="ts">
import { h } from "vue"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ImagePlus, Images, Plus, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { toast } from "~/stores/toast"
import { initials, toneVar, type Tone } from "~/lib/mx"
import { Camera, Check } from "lucide-vue-next"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const lineExport = useLineExport("campaign_name", "Người báo")
// Phone screen (approved concept H6, 2026-10-09): counts on the header, a card per ticket with its three steps,
// the photos on tap, the answer buttons for those who may answer, and a floating "Báo mất đơn".
const phone = usePhone()
// Same key as RecordPage's list, so on a computer this shares its one request (the detail dialog reads from it).
const tickets = useQuery({ queryKey: ["/api/v1/lost-orders"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/lost-orders") })
const tFilter = ref("")
const tAll = computed(() => tickets.data.value?.data ?? [])
const tCount = (st: string) => tAll.value.filter((t) => (st === "open" ? t.status === "received" || t.status === "adv_confirmed" : t.status === st)).length
const tList = computed(() => tAll.value.filter((t) => !tFilter.value || (tFilter.value === "open" ? t.status === "received" || t.status === "adv_confirmed" : t.status === tFilter.value)))
const tStep = (st: unknown) => (st === "received" ? 1 : st === "adv_confirmed" ? 2 : 3)
const tTone = (st: unknown): Tone => (st === "received" ? "orange" : st === "adv_confirmed" ? "blue" : st === "recorded" ? "green" : "red")
const actionsFor = (row: Record<string, unknown>) => tActs(row)
function tActs(row: Record<string, unknown>): [string, string][] {
  const out: [string, string][] = []
  if (row.status === "received" && answer.value) out.push(["adv_confirmed", "Xác nhận"], ["rejected", "Từ chối"])
  if (row.status === "adv_confirmed" && admin.value) out.push(["recorded", "Ghi nhận"], ["rejected", "Từ chối"])
  return out
}
const { can } = useAccess()
const client = useQueryClient()
// Steps: 3RD tiếp nhận → ADV xác nhận → Ghi nhận thành công, or Từ chối. The advertiser's answer (ADV xác nhận /
// từ chối) needs "Xử lý báo mất đơn" — the role Advertiser, on its own campaigns; recording needs the admin.
const admin = computed(() => can("settings.manage"))
const answer = computed(() => admin.value || can("lost_orders.manage"))
async function advance(row: Record<string, unknown>, status: string, label: string) {
  const note = await askText({ kind: status === "rejected" ? "danger" : "info", title: `${label} phiếu ${row.code}?`, ok: label, input: { label: "Ghi chú (không bắt buộc)", multiline: true } })
  if (note === null) return
  try {
    await api(`/api/v1/lost-orders/${row.id}`, { method: "PUT", body: { status, note } })
    await client.invalidateQueries({ queryKey: ["/api/v1/lost-orders"] })
    toast({ tone: "success", title: `Đã ${label.toLowerCase()} phiếu ${row.code}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không cập nhật được phiếu") })
  }
}
function actions(row: Record<string, unknown>) {
  const out: [string, string][] = []
  if (row.status === "received" && answer.value) out.push(["adv_confirmed", "Xác nhận"], ["rejected", "Từ chối"])
  if (row.status === "adv_confirmed" && admin.value) out.push(["recorded", "Ghi nhận"], ["rejected", "Từ chối"])
  return h("span", { class: "lost-acts" }, out.map(([s, l]) => h("button", { type: "button", class: s === "rejected" ? "lost-no" : "lost-ok", onClick: () => advance(row, s, l) }, l)))
}
const columns = computed(() => [
  { accessorKey: "code", header: "Mã phiếu" },
  { accessorKey: "reporter_name", header: "Người báo", cell: (info: { row: { original: Record<string, unknown> } }) => {
    const r = info.row.original
    return r.reporter_name ? h("span", { class: "lost-who" }, [String(r.reporter_name), r.reporter_code ? h("small", String(r.reporter_code)) : null]) : "—"
  }, meta: { added: "2026-11-05" } },
  { accessorKey: "order_code", header: "Mã đơn" },
  { accessorKey: "campaign_name", header: "Chiến dịch" },
  { accessorKey: "customer_phone", header: "SĐT" },
  { accessorKey: "occurred_at", header: "Ngày phát sinh", cell: (info: { getValue: () => unknown }) => String(info.getValue() || "").split("-").reverse().join("/") || "—" },
  { accessorKey: "sale_amount", header: "Số tiền", cell: (info: { getValue: () => unknown }) => (Number(info.getValue()) ? formatMinor(Number(info.getValue())) : "—") },
  { accessorKey: "status_label", header: "Trạng thái" },
  { id: "files", header: "Ảnh", enableSorting: false, cell: (info: { row: { original: Record<string, unknown> } }) => {
    const files = (info.row.original.files as string[] | undefined) ?? []
    return h("button", { type: "button", class: files.length ? "lost-pics" : "lost-pics lost-pics--none", onClick: () => openGallery(info.row.original) }, files.length ? `${files.length} ảnh` : "Chưa có ảnh")
  } },
  ...(answer.value ? [{ id: "actions", header: "", enableSorting: false, cell: (info: { row: { original: Record<string, unknown> } }) => actions(info.row.original) }] : []),
])
// Tạo phiếu (owner, 2026-10-08: "Báo mất đơn mà k cho tạo?"): anyone who sees the report files a ticket for an
// order the partner did not record; it starts at "3RD tiếp nhận" and the admins / advertiser take it from there.
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/campaigns") })
const campaignOptions = computed(() => (campaigns.data.value?.data ?? []).map((c) => ({ value: c.name, label: c.name })))
const blank = () => ({ campaign_name: "", order_code: "", customer_phone: "", occurred_at: "", sale_amount: null as number | null, description: "" })
const form = reactive(blank())
// Ảnh chứng minh (owner, 2026-10-08): at least one screenshot of the order goes with every ticket.
const picks = ref<{ file: File; url: string }[]>([])
function addPicks(e: Event) {
  const input = e.target as HTMLInputElement
  for (const file of Array.from(input.files ?? [])) {
    if (picks.value.length >= 8) break
    picks.value.push({ file, url: URL.createObjectURL(file) })
  }
  input.value = ""
}
function dropPick(i: number) {
  URL.revokeObjectURL(picks.value[i]!.url)
  picks.value.splice(i, 1)
}
async function sendFiles(ticket: string, files: File[]) {
  const body = new FormData()
  for (const f of files) body.append("file", f)
  await api(`/api/v1/lost-orders/${ticket}/files`, { method: "POST", body })
}
const createOpen = ref(false)
const saving = ref(false)
const formError = ref("")
function startCreate() {
  Object.assign(form, blank())
  picks.value.forEach((p) => URL.revokeObjectURL(p.url))
  picks.value = []
  formError.value = ""
  createOpen.value = true
}
async function submit() {
  formError.value = ""
  if (!form.campaign_name) return (formError.value = "Chọn chiến dịch")
  if (!form.order_code.trim()) return (formError.value = "Nhập mã đơn")
  if (!picks.value.length) return (formError.value = "Thêm ít nhất 1 ảnh chứng minh đơn hàng")
  saving.value = true
  try {
    const res = await api<{ data: { id: string; code: string } }>("/api/v1/lost-orders", { method: "POST", body: { ...form, sale_amount: form.sale_amount ?? 0 } })
    try {
      await sendFiles(res.data.id, picks.value.map((p) => p.file))
    } catch (err) {
      toast({ tone: "error", title: errorMessage(err, `Phiếu ${res.data.code} đã gửi nhưng chưa lưu được ảnh — mở phiếu để thêm lại`) })
    }
    await client.invalidateQueries({ queryKey: ["/api/v1/lost-orders"] })
    toast({ tone: "success", title: `Đã gửi phiếu ${res.data.code}` })
    createOpen.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không gửi được phiếu")
  } finally {
    saving.value = false
  }
}
// Xem / thêm ảnh của một phiếu.
const gallery = ref<{ id: string; code: string; files: string[] } | null>(null)
const big = ref("")
const adding = ref(false)
function openGallery(row: Record<string, unknown>) {
  gallery.value = { id: String(row.id), code: String(row.code), files: [...((row.files as string[] | undefined) ?? [])] }
  big.value = ""
}
const fileURL = (ticket: string, file: string) => `/api/v1/lost-orders/${ticket}/files/${file}`
async function addToTicket(e: Event) {
  const input = e.target as HTMLInputElement
  const files = Array.from(input.files ?? [])
  input.value = ""
  if (!gallery.value || !files.length) return
  adding.value = true
  try {
    await sendFiles(gallery.value.id, files)
    await client.invalidateQueries({ queryKey: ["/api/v1/lost-orders"] })
    const rows = await api<{ data: Record<string, unknown>[] }>("/api/v1/lost-orders")
    const row = rows.data.find((r) => r.id === gallery.value!.id)
    if (row) gallery.value.files = [...((row.files as string[] | undefined) ?? [])]
    toast({ tone: "success", title: `Đã thêm ${files.length} ảnh` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thêm được ảnh") })
  } finally {
    adding.value = false
  }
}
// Chi tiết phiếu (owner, 2026-11-05: "đéo bấm xem được chi tiết luôn"): a tap on a row opens everything about the
// ticket — who filed it, the order, the description, the photos — and its Lịch sử xử lý (who did each step, when).
type Step = { status?: string; label?: string; note?: string; by?: string; at?: string }
const detailId = ref("")
const detail = computed(() => tAll.value.find((t) => String(t.id) === detailId.value) ?? null)
const openDetail = (row: Record<string, unknown>) => { detailId.value = String(row.id) }
const steps = computed(() => [...((detail.value?.history as Step[] | undefined) ?? [])].reverse())
const when = (iso?: unknown) => (iso ? new Date(String(iso)).toLocaleString("vi-VN", { dateStyle: "short", timeStyle: "short" }) : "—")
const ymd = (v: unknown) => String(v || "").split("-").reverse().join("/") || "—"
const statuses = [
  { label: "3RD tiếp nhận", value: "received" },
  { label: "ADV xác nhận", value: "adv_confirmed" },
  { label: "Ghi nhận thành công", value: "recorded" },
  { label: "Đã từ chối", value: "rejected" },
]
</script>
<template>
  <div>
  <div v-if="phone" class="mx-page">
    <MxHero title="Báo mất đơn" sub="Gửi phiếu kèm ảnh, theo dõi từng bước" fallback="/menu" short>
      <div class="mlo-sum">
        <span><b>{{ tCount("open") }}</b><small>Đang xử lý</small></span>
        <span><b>{{ tCount("recorded") }}</b><small>Thành công</small></span>
        <span><b>{{ tCount("rejected") }}</b><small>Từ chối</small></span>
      </div>
    </MxHero>
    <div class="mx-body">
      <div class="mx-chips">
        <button type="button" class="mx-chip" :aria-pressed="!tFilter" @click="tFilter = ''">Tất cả <b>{{ tAll.length }}</b></button>
        <button type="button" class="mx-chip" :aria-pressed="tFilter === 'open'" @click="tFilter = 'open'">Đang xử lý</button>
        <button type="button" class="mx-chip" :aria-pressed="tFilter === 'recorded'" @click="tFilter = 'recorded'">Thành công</button>
        <button type="button" class="mx-chip" :aria-pressed="tFilter === 'rejected'" @click="tFilter = 'rejected'">Từ chối</button>
      </div>
      <article v-for="t in tList" :key="String(t.id)" class="mx-card mlo-t">
        <button type="button" class="mlo-t__head" @click="openDetail(t)">
          <MxCover :name="String(t.campaign_name || '?')" :height="46" class="mlo-t__logo" :logo="false" /><span class="mlo-t__ini">{{ initials(String(t.campaign_name || "?")) }}</span>
          <span class="mx-row__main"><b>{{ t.campaign_name || "—" }}</b><small>{{ t.code }} · #{{ t.order_code }}{{ t.occurred_at ? ` · ${String(t.occurred_at).split("-").reverse().slice(0, 2).join("/")}` : "" }}</small><small v-if="t.reporter_name">Người báo: {{ t.reporter_name }}</small></span>
          <span class="mx-pill" :style="toneVar(tTone(t.status))">{{ t.status_label }}</span>
        </button>
        <div class="mlo-steps" :style="{ '--c': `var(--mx-${tTone(t.status)})` }">
          <template v-for="i in 3" :key="i">
            <span class="mlo-dot" :class="{ on: i <= tStep(t.status) }"><Check v-if="i <= tStep(t.status)" :size="13" :stroke-width="3.2" /></span>
            <span v-if="i < 3" class="mlo-line" :class="{ on: i < tStep(t.status) }" />
          </template>
        </div>
        <div class="mlo-labels"><span>Tiếp nhận</span><span>ADV xác nhận</span><span>Kết quả</span></div>
        <div class="mlo-foot">
          <button type="button" class="mlo-pics" @click="openGallery(t)"><Camera :size="15" /> {{ ((t.files as string[] | undefined) ?? []).length }} ảnh</button>
          <span class="mlo-acts">
            <button v-for="[st, l] in tActs(t)" :key="st" type="button" class="mx-btn mx-btn--sm" :class="{ 'mx-btn--soft': st === 'rejected' }" @click="advance(t, st, l)">{{ l }}</button>
          </span>
        </div>
      </article>
      <p v-if="tickets.data.value && !tList.length" class="mx-empty">Chưa có phiếu nào.</p>
    </div>
    <button v-if="can('leads.read')" type="button" class="mx-fab" @click="startCreate"><Camera :size="20" /> Báo mất đơn</button>
  </div>
  <RecordPage v-else :export-extra="lineExport" title="Báo mất đơn" module="leads" path="/api/v1/lost-orders" :columns="columns" :row-click="openDetail" search :status-options="statuses" date-field="created_at" description="Báo đơn khách đã làm nhưng đối tác chưa ghi nhận. Phiếu đi qua: 3RD tiếp nhận → ADV xác nhận → Ghi nhận thành công.">
    <template #actions>
      <Button v-if="can('leads.read')" type="button" @click="startCreate"><Plus :size="15" /> Tạo phiếu</Button>
    </template>
  </RecordPage>
  <FormDialog v-if="createOpen" :open="createOpen" title="Báo mất đơn" description="Điền thông tin đơn bị thiếu. Phiếu được gửi tới bộ phận xử lý và Advertiser." @update:open="(v) => (createOpen = v)">
    <form class="lost-form" @submit.prevent="submit">
      <Field label="Chiến dịch *"><Select v-model="form.campaign_name" :options="campaignOptions" searchable placeholder="Chọn chiến dịch" /></Field>
      <Field label="Mã đơn / mã hồ sơ *"><Input v-model="form.order_code" placeholder="Mã đơn bên đối tác" /></Field>
      <Field label="SĐT khách hàng"><Input v-model="form.customer_phone" inputmode="tel" placeholder="09xxxxxxxx" /></Field>
      <Field label="Ngày phát sinh"><Input v-model="form.occurred_at" type="date" /></Field>
      <Field label="Giá trị đơn"><RateInput v-model="form.sale_amount" kind="fixed" placeholder="Không bắt buộc" /></Field>
      <Field label="Mô tả" class="lost-wide"><Textarea v-model="form.description" rows="3" placeholder="Khách làm lúc nào, qua link nào, đối tác báo gì…" /></Field>
      <Field label="Ảnh chứng minh đơn hàng * (tối đa 8 ảnh)" class="lost-wide">
        <div class="lost-picks">
          <figure v-for="(p, i) in picks" :key="p.url" class="lost-pick"><img :src="p.url" alt="" /><button type="button" aria-label="Bỏ ảnh" @click="dropPick(i)"><X :size="13" /></button></figure>
          <label v-if="picks.length < 8" class="lost-add"><ImagePlus :size="20" /><span>Thêm ảnh</span><input type="file" accept="image/*" multiple hidden @change="addPicks" /></label>
        </div>
        <small class="lost-hint">Ảnh chụp hồ sơ / đơn trên app đối tác, tin nhắn xác nhận… JPG, PNG, mỗi ảnh tối đa 8 MB.</small>
      </Field>
      <p v-if="formError" class="lost-err lost-wide">{{ formError }}</p>
      <div class="lost-foot lost-wide">
        <Button type="button" variant="outline" :disabled="saving" @click="createOpen = false">Hủy</Button>
        <Button type="submit" :disabled="saving">Gửi phiếu</Button>
      </div>
    </form>
  </FormDialog>
  <FormDialog v-if="detail" :open="Boolean(detail)" size="lg" :title="`Phiếu ${detail.code}`" :description="String(detail.status_label || '')" @update:open="(v) => { if (!v) detailId = '' }">
    <div class="lost-detail">
      <dl class="lost-dl">
        <div><dt>Người báo</dt><dd>{{ detail.reporter_name || "—" }}<small v-if="detail.reporter_code"> · {{ detail.reporter_code }}</small><small v-if="detail.reporter_email"> · {{ detail.reporter_email }}</small></dd></div>
        <div><dt>Ngày gửi phiếu</dt><dd>{{ when(detail.created_at) }}</dd></div>
        <div><dt>Chiến dịch</dt><dd>{{ detail.campaign_name || "—" }}</dd></div>
        <div><dt>Mã đơn / hồ sơ</dt><dd>{{ detail.order_code || "—" }}</dd></div>
        <div><dt>SĐT khách</dt><dd>{{ detail.customer_phone || "—" }}</dd></div>
        <div><dt>Ngày phát sinh</dt><dd>{{ ymd(detail.occurred_at) }}</dd></div>
        <div><dt>Giá trị đơn</dt><dd>{{ Number(detail.sale_amount) ? formatMinor(Number(detail.sale_amount)) : "—" }}</dd></div>
        <div><dt>Trạng thái</dt><dd>{{ detail.status_label }}</dd></div>
        <div class="lost-wide"><dt>Mô tả</dt><dd class="lost-desc">{{ detail.description || "—" }}</dd></div>
      </dl>
      <section>
        <h4 class="lost-h">Ảnh chứng minh</h4>
        <div class="lost-picks">
          <button v-for="f in ((detail.files as string[] | undefined) ?? [])" :key="f" type="button" class="lost-pick" @click="openGallery(detail); big = fileURL(String(detail.id), f)"><img :src="fileURL(String(detail.id), f)" alt="" loading="lazy" /></button>
          <button type="button" class="lost-add" @click="openGallery(detail)"><Images :size="20" /><span>{{ ((detail.files as string[] | undefined) ?? []).length ? "Xem / thêm" : "Thêm ảnh" }}</span></button>
        </div>
      </section>
      <section>
        <h4 class="lost-h">Lịch sử xử lý</h4>
        <ol class="lost-steps">
          <li v-for="(st, i) in steps" :key="i"><b>{{ st.label || st.status }}</b><span>{{ st.by || "—" }} · {{ when(st.at) }}</span><p v-if="st.note">{{ st.note }}</p></li>
          <li v-if="!steps.length"><span>Chưa có bước nào được ghi.</span></li>
        </ol>
      </section>
      <div v-if="actionsFor(detail).length" class="lost-foot">
        <Button v-for="[st, l] in actionsFor(detail)" :key="st" type="button" :variant="st === 'rejected' ? 'outline' : 'default'" @click="advance(detail, st, l)">{{ l }}</Button>
      </div>
    </div>
  </FormDialog>
  <FormDialog v-if="gallery" :open="Boolean(gallery)" size="lg" :title="`Ảnh phiếu ${gallery.code}`" :description="gallery.files.length ? `${gallery.files.length} ảnh chứng minh` : 'Phiếu chưa có ảnh'" @update:open="(v) => { if (!v) gallery = null }">
    <div class="lost-gallery">
      <img v-if="big" :src="big" alt="" class="lost-big" @click="big = ''" />
      <div class="lost-picks">
        <button v-for="f in gallery.files" :key="f" type="button" class="lost-pick" @click="big = fileURL(gallery.id, f)"><img :src="fileURL(gallery.id, f)" alt="" loading="lazy" /></button>
        <label v-if="gallery.files.length < 8" class="lost-add" :class="{ 'lost-add--busy': adding }"><ImagePlus :size="20" /><span>Thêm ảnh</span><input type="file" accept="image/*" multiple hidden :disabled="adding" @change="addToTicket" /></label>
      </div>
      <p v-if="!gallery.files.length" class="lost-hint"><Images :size="14" /> Người gửi phiếu hoặc admin thêm ảnh ở đây.</p>
    </div>
  </FormDialog>
  </div>
</template>
<style scoped>
:deep(.lost-acts) { display: inline-flex; gap: 6px; }
:deep(.lost-acts button) { padding: 3px 10px; border-radius: 999px; border: 1px solid currentColor; background: transparent; font: inherit; font-size: .8rem; cursor: pointer; }
:deep(.lost-ok) { color: #15803d; }
:deep(.lost-no) { color: #dc2626; }
.lost-form { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.lost-wide { grid-column: 1 / -1; }
.lost-err { margin: 0; color: #dc2626; font-size: .88rem; }
.lost-foot { display: flex; justify-content: flex-end; gap: 8px; }
@media (max-width: 600px) { .lost-form { grid-template-columns: 1fr; } }
.lost-picks { display: flex; flex-wrap: wrap; gap: 8px; }
.lost-pick { position: relative; width: 92px; height: 92px; margin: 0; padding: 0; border-radius: 10px; overflow: hidden; border: 1px solid var(--hub-line, #e5e7eb); background: var(--hub-card, #fff); cursor: pointer; }
.lost-pick img { width: 100%; height: 100%; object-fit: cover; display: block; }
.lost-pick button { position: absolute; top: 4px; right: 4px; display: grid; place-items: center; width: 22px; height: 22px; border: 0; border-radius: 50%; background: rgba(0, 0, 0, .6); color: #fff; cursor: pointer; }
.lost-add { display: grid; place-items: center; align-content: center; gap: 4px; width: 92px; height: 92px; border-radius: 10px; border: 1.5px dashed var(--hub-line, #cbd5e1); color: var(--hub-muted, #6b7280); font-size: .78rem; cursor: pointer; }
.lost-add:hover { border-color: var(--hub-accent, #6d4aff); color: var(--hub-accent, #6d4aff); }
.lost-add--busy { opacity: .5; pointer-events: none; }
.lost-hint { display: inline-flex; gap: 6px; align-items: center; color: var(--hub-muted, #6b7280); font-size: .78rem; margin: 0; }
.lost-gallery { display: grid; gap: 12px; }
.lost-big { width: 100%; max-height: 60vh; object-fit: contain; border-radius: 10px; background: #0f172a; cursor: zoom-out; }
:deep(.lost-who) { display: inline-flex; flex-direction: column; line-height: 1.25; }
:deep(.lost-who small) { color: var(--hub-muted, #6b7280); font-size: .76rem; }
.lost-detail { display: grid; gap: 16px; }
.lost-dl { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 16px; margin: 0; }
.lost-dl dt { font-size: .76rem; color: var(--hub-muted, #6b7280); }
.lost-dl dd { margin: 2px 0 0; font-weight: 600; }
.lost-dl dd small { font-weight: 400; color: var(--hub-muted, #6b7280); }
.lost-desc { white-space: pre-wrap; font-weight: 400 !important; }
.lost-h { margin: 0 0 8px; font-size: .9rem; font-weight: 700; }
.lost-steps { display: grid; gap: 10px; margin: 0; padding: 0 0 0 16px; border-left: 2px solid var(--hub-line, #e5e7eb); list-style: none; }
.lost-steps li { display: grid; gap: 2px; }
.lost-steps li span { font-size: .8rem; color: var(--hub-muted, #6b7280); }
.lost-steps li p { margin: 2px 0 0; font-size: .86rem; white-space: pre-wrap; }
@media (max-width: 600px) { .lost-dl { grid-template-columns: 1fr; } }
:deep(.lost-pics) { padding: 3px 10px; border-radius: 999px; border: 1px solid var(--hub-accent, #6d4aff); background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .8rem; cursor: pointer; white-space: nowrap; }
:deep(.lost-pics--none) { border-color: #dc2626; color: #dc2626; }
</style>
<style scoped>
.mlo-sum { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; margin-top: 14px; }
.mlo-sum span { display: flex; flex-direction: column; gap: 2px; padding: 12px; border-radius: 16px; background: rgba(255, 255, 255, .18); }
.mlo-sum b { font-size: 22px; font-weight: 900; }
.mlo-sum small { font-size: 11.5px; opacity: .92; }
.mlo-t { gap: 12px; padding: 14px; }
.mlo-t__head { position: relative; display: flex; align-items: center; gap: 12px; border: 0; background: none; padding: 0; font: inherit; color: inherit; text-align: left; cursor: pointer; }
.mlo-t__logo { flex: 0 0 46px; border-radius: 15px !important; }
.mlo-t__ini { position: absolute; left: 0; top: 50%; transform: translateY(-50%); width: 46px; text-align: center; color: #fff; font-weight: 900; font-size: 15px; z-index: 3; }
.mlo-steps { display: flex; align-items: center; }
.mlo-dot { flex-shrink: 0; width: 24px; height: 24px; border-radius: 50%; background: var(--mx-line); color: #fff; display: grid; place-items: center; }
.mlo-dot.on { background: var(--c); }
.mlo-line { flex: 1; height: 4px; margin: 0 4px; border-radius: 999px; background: var(--mx-line); }
.mlo-line.on { background: var(--c); }
.mlo-labels { display: flex; justify-content: space-between; font-size: 11px; color: var(--mx-muted); margin-top: -6px; }
.mlo-foot { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.mlo-pics { display: inline-flex; align-items: center; gap: 5px; height: 32px; padding: 0 12px; border-radius: 999px; border: 0; background: var(--mx-violet-t); color: var(--mx-violet); font: inherit; font-size: 12.5px; font-weight: 700; cursor: pointer; }
.mlo-acts { display: flex; gap: 6px; }
</style>
