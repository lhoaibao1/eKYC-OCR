<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { BadgeCheck, ChevronLeft, ChevronRight, CircleAlert, Clock, RotateCw, Search, ZoomIn, ZoomOut } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { actionLabel, type Action } from "~/lib/ekyc"

// Admin / Sale Admin check each new member's CCCD and portrait against the data read from the card, then
// approve the account (the contract step comes later) or send it back with a reason.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Kyc = {
  user_id: string; status: "requested" | "pending" | "approved" | "rejected"; id_number: string; old_id_number: string; full_name: string
  date_of_birth: string; gender: string; address: string; issue_date: string; from_qr: boolean; note: string; submitted_at: number; reviewed_at: number
  liveness?: { action: Action; at_ms: number; photo: boolean }[]; device?: string; ip?: string
}
type Row = { kyc: Kyc; email: string; display_name: string; rd_code: string; uid_code: string }
const client = useQueryClient()
const key = ["/api/v1/tenant/kyc"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Row[] }>("/api/v1/tenant/kyc") })
const tab = ref<"pending" | "approved" | "rejected" | "requested">("pending")
// Search and pages (owner, 2026-10-18: "đéo có phân trang"): name, email, RD / UID code or CCCD; newest first.
const q = ref("")
const page = ref(0)
const size = ref(20)
const fold = (v: unknown) => String(v ?? "").normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/đ/g, "d").replace(/Đ/g, "D").toLowerCase()
const all = computed(() => {
  const needle = fold(q.value.trim())
  return (query.data.value?.data ?? [])
    .filter((r) => r.kyc.status === tab.value)
    .filter((r) => !needle || [r.kyc.full_name, r.display_name, r.email, r.rd_code, r.uid_code, r.kyc.id_number].some((v) => fold(v).includes(needle)))
    .sort((a, b) => (b.kyc.submitted_at || 0) - (a.kyc.submitted_at || 0))
})
const rows = computed(() => all.value.slice(page.value * size.value, (page.value + 1) * size.value))
watch([tab, q, size], () => { page.value = 0 })
const count = (s: string) => (query.data.value?.data ?? []).filter((r) => r.kyc.status === s).length
const openId = ref("")
const current = computed(() => (query.data.value?.data ?? []).find((r) => r.kyc.user_id === openId.value))
const note = ref("")
const busy = ref(false)
// Photo viewer inside the review dialog (owner, 2026-10-03: the old full-screen viewer sat outside the dialog, so
// closing it closed the whole review, and big photos ran off the screen). -1 = showing the details.
const zoom = ref(-1)
const turn = ref(0) // rotation in quarter turns
const full = ref(false) // actual size, scrollable
const shots = computed(() => (current.value ? sidesOf(current.value) : []))
const shot = computed(() => shots.value[zoom.value])
function view(i: number) {
  zoom.value = (i + shots.value.length) % shots.value.length
  turn.value = 0
  full.value = false
}
function closeDialog(open: boolean) {
  if (open) return
  if (zoom.value >= 0) { zoom.value = -1; return } // Esc / × while a photo is open: back to the details
  openId.value = ""
}
function keys(e: KeyboardEvent) {
  if (zoom.value < 0) return
  if (e.key === "ArrowRight") view(zoom.value + 1)
  if (e.key === "ArrowLeft") view(zoom.value - 1)
}
onMounted(() => window.addEventListener("keydown", keys))
onBeforeUnmount(() => window.removeEventListener("keydown", keys))
watch(openId, () => { zoom.value = -1 })
const labels = { pending: "Chờ phê duyệt định danh", approved: "Phê duyệt tài khoản thành công", rejected: "Đã trả lại", requested: "Đã yêu cầu làm lại" } as const
// The card, the portrait, then one photo per step of the random face check.
const sidesOf = (r: Row) => [
  { side: "front", label: "Mặt trước", face: false },
  { side: "back", label: "Mặt sau", face: false },
  { side: "portrait", label: "Chân dung", face: true },
  ...(r.kyc.liveness ?? []).flatMap((st, i) => (st.photo ? [{ side: `step_${i}`, label: `${actionLabel[st.action] ?? st.action} · ${(st.at_ms / 1000).toFixed(1)}s`, face: true }] : [])),
]
const img = (r: Row, side: string) => `/api/v1/tenant/kyc/${r.kyc.user_id}/${side}?t=${r.kyc.submitted_at}`
const vnDate = (iso: string) => (iso ? iso.split("-").reverse().join("/") : "—")
const when = (unix: number) => (unix ? new Date(unix * 1000).toLocaleString("vi-VN") : "")

async function decide(decision: "approved" | "rejected") {
  if (!current.value) return
  if (decision === "rejected" && !note.value.trim()) {
    toast({ tone: "error", title: "Ghi lý do để người dùng chụp lại cho đúng" })
    return
  }
  busy.value = true
  try {
    await api(`/api/v1/tenant/kyc/${current.value.kyc.user_id}/review`, { method: "POST", body: { decision, note: note.value } })
    await client.invalidateQueries({ queryKey: key })
    await client.invalidateQueries({ queryKey: ["/api/v1/publishers"] })
    toast({ tone: "success", title: decision === "approved" ? "Phê duyệt tài khoản thành công" : "Đã trả lại hồ sơ" })
    openId.value = ""
    note.value = ""
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Đối tác" title="Duyệt định danh" description="Đối chiếu ảnh CCCD và chân dung với thông tin đọc từ thẻ rồi phê duyệt tài khoản." />
    <div class="kr-tabs" role="tablist">
      <button v-for="t in (['pending', 'approved', 'rejected', 'requested'] as const)" :key="t" type="button" role="tab" :aria-selected="tab === t" @click="tab = t">
        {{ labels[t] }} <span>{{ count(t) }}</span>
      </button>
    </div>
    <label class="kr-search"><Search :size="16" /><input v-model="q" type="text" inputmode="search" enterkeyhint="search" autocomplete="off" placeholder="Tìm tên, email, mã RD / UID, số CCCD" aria-label="Tìm hồ sơ" /></label>
    <LoadingState v-if="query.isPending.value" />
    <ErrorState v-else-if="query.isError.value" title="Không tải được danh sách" body="Thử tải lại trang." />
    <EmptyState v-else-if="!rows.length" :title="q ? `Không có hồ sơ nào khớp “${q}”` : tab === 'pending' ? 'Không có hồ sơ nào chờ duyệt' : 'Chưa có hồ sơ nào'" :body="q ? 'Thử tìm theo tên, email, mã RD hoặc số CCCD khác.' : 'Người mới đăng ký gửi định danh xong sẽ hiện ở đây.'" />
    <div v-else class="nova-card kr-list">
      <button v-for="r in rows" :key="r.kyc.user_id" type="button" class="kr-row" @click="openId = r.kyc.user_id; note = ''">
        <img v-if="r.kyc.submitted_at" :src="img(r, 'portrait')" alt="" loading="lazy" /><span v-else class="kr-noimg" />
        <div>
          <strong>{{ r.kyc.full_name || r.display_name }}</strong>
          <small>{{ r.rd_code || "—" }} · {{ r.uid_code || "—" }} · {{ r.email }}</small>
        </div>
        <span class="kr-muted">CCCD {{ r.kyc.id_number }}</span>
        <span class="kr-muted">{{ when(r.kyc.submitted_at) }}</span>
        <span class="kr-badge" :class="`kr-badge--${r.kyc.status}`">
          <BadgeCheck v-if="r.kyc.status === 'approved'" :size="13" /><Clock v-else-if="r.kyc.status === 'pending'" :size="13" /><CircleAlert v-else :size="13" />
          {{ labels[r.kyc.status] }}
        </span>
      </button>
    </div>
    <Pagination v-if="all.length > 5" :start="all.length ? page * size + 1 : 0" :end="Math.min((page + 1) * size, all.length)" :total="all.length" :page-size="size" :can-previous="page > 0" :can-next="(page + 1) * size < all.length" @previous="page--" @next="page++" @update:page-size="size = $event" />

    <FormDialog v-if="current" :open="Boolean(current)" size="lg" :title="current.kyc.full_name || current.display_name" :description="`${current.rd_code} · ${current.uid_code} · ${current.email}`" @update:open="closeDialog">
      <div v-if="shot" class="kr-viewer">
        <div class="kr-viewer__bar">
          <button type="button" class="kr-viewer__back" @click="zoom = -1"><ChevronLeft :size="16" /> Quay lại hồ sơ</button>
          <span class="kr-viewer__label">{{ shot.label }} · {{ zoom + 1 }}/{{ shots.length }}</span>
          <span class="kr-viewer__tools">
            <button type="button" aria-label="Ảnh trước" title="Ảnh trước (←)" @click="view(zoom - 1)"><ChevronLeft :size="18" /></button>
            <button type="button" aria-label="Ảnh sau" title="Ảnh sau (→)" @click="view(zoom + 1)"><ChevronRight :size="18" /></button>
            <button type="button" aria-label="Xoay ảnh" title="Xoay 90°" @click="turn = (turn + 1) % 4"><RotateCw :size="17" /></button>
            <button type="button" :aria-label="full ? 'Vừa khung' : 'Kích thước thật'" :title="full ? 'Vừa khung' : 'Kích thước thật'" @click="full = !full"><ZoomOut v-if="full" :size="17" /><ZoomIn v-else :size="17" /></button>
          </span>
        </div>
        <div class="kr-viewer__stage" :class="{ 'kr-viewer__stage--full': full }">
          <div class="kr-viewer__frame">
            <img :src="img(current, shot.side)" :alt="shot.label" :style="{ transform: `translate(-50%, -50%) rotate(${turn * 90}deg)` }" :class="{ 'kr-viewer__img--side': turn % 2 === 1 }" @click="full = !full" />
          </div>
        </div>
      </div>
      <div v-else class="kr-detail hub-scroll-form">
        <div v-if="current.kyc.submitted_at" class="kr-shots">
          <figure v-for="(x, i) in sidesOf(current)" :key="x.side" :class="{ 'kr-face': x.face }">
            <img :src="img(current, x.side)" :alt="x.label" @click="view(i)" />
            <figcaption>{{ x.label }}</figcaption>
          </figure>
        </div>
        <div class="kr-data">
          <div><span>Số CCCD</span><b>{{ current.kyc.id_number }}</b></div>
          <div><span>Họ và tên</span><b>{{ current.kyc.full_name }}</b></div>
          <div><span>Ngày sinh</span><b>{{ vnDate(current.kyc.date_of_birth) }}</b></div>
          <div><span>Giới tính</span><b>{{ current.kyc.gender || "—" }}</b></div>
          <div><span>Ngày cấp</span><b>{{ vnDate(current.kyc.issue_date) }}</b></div>
          <div v-if="current.kyc.old_id_number"><span>CMND cũ</span><b>{{ current.kyc.old_id_number }}</b></div>
          <div class="kr-wide"><span>Thường trú</span><b>{{ current.kyc.address || "—" }}</b></div>
          <div class="kr-wide"><span>Thiết bị gửi</span><b>{{ current.kyc.device || "—" }} · IP {{ current.kyc.ip || "—" }}</b></div>
          <div class="kr-wide"><span>Nguồn dữ liệu</span><b>{{ current.kyc.from_qr ? "Mã QR trên thẻ" : "Đọc chữ trên thẻ, người dùng xác nhận — đối chiếu kỹ với ảnh" }}</b></div>
        </div>
        <p v-if="current.kyc.status === 'rejected'" class="kr-note">Lý do đã trả lại: {{ current.kyc.note }}</p>
        <template v-if="current.kyc.status === 'pending'">
          <Field label="Lý do trả lại (bắt buộc khi trả lại)"><Textarea v-model="note" rows="2" maxlength="500" placeholder="Ví dụ: ảnh mặt trước bị lóa, không đọc được số CCCD" /></Field>
          <div class="kr-actions">
            <Button type="button" :disabled="busy" @click="decide('approved')"><BadgeCheck :size="15" /> Phê duyệt</Button>
            <Button type="button" variant="outline" :disabled="busy" @click="decide('rejected')">Trả lại</Button>
          </div>
          <p class="kr-muted">Chưa có bước ký hợp đồng: phê duyệt định danh sẽ phê duyệt luôn tài khoản.</p>
        </template>
      </div>
    </FormDialog>
  </div>
</template>
<style scoped>
.kr-tabs { display: flex; flex-wrap: wrap; gap: 8px; }
.kr-tabs button { display: inline-flex; align-items: center; gap: 8px; padding: 7px 14px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .88rem; cursor: pointer; }
.kr-tabs button[aria-selected="true"] { background: var(--hub-accent, var(--color-brand)); border-color: transparent; color: #fff !important; }
.kr-tabs button[aria-selected="true"] span { background: rgba(255, 255, 255, .25); color: #fff; }
.kr-tabs span { min-width: 20px; padding: 0 6px; border-radius: 999px; background: color-mix(in srgb, currentColor 14%, transparent); font-size: .76rem; text-align: center; }
.kr-search { position: relative; display: block; max-width: 460px; color: var(--hub-muted, var(--color-body-subtle)); }
.kr-search > svg { position: absolute; left: 13px; top: 50%; transform: translateY(-50%); pointer-events: none; z-index: 1; }
html .kr-search input, html.hub-astra .kr-search input { width: 100%; height: 42px; padding-left: 38px !important; }
.kr-list { display: grid; gap: 4px; padding: 6px; }
.kr-row { display: grid; grid-template-columns: 44px minmax(0, 1.6fr) 1fr 1fr auto; align-items: center; gap: 12px; padding: 8px 10px; border: 0; border-radius: 12px; background: transparent; color: inherit; font: inherit; text-align: left; cursor: pointer; }
.kr-row:hover { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 7%, transparent); }
.kr-noimg { width: 44px; height: 44px; border-radius: 50%; background: var(--hub-line, #e5e7eb); }
.kr-row img { width: 44px; height: 44px; border-radius: 50%; object-fit: cover; background: var(--hub-line, #e5e7eb); }
.kr-row div { display: grid; min-width: 0; }
.kr-row strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.kr-row small, .kr-muted { font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle)); }
.kr-badge { display: inline-flex; align-items: center; gap: 5px; padding: 3px 10px; border-radius: 999px; font-size: .76rem; font-weight: 600; white-space: nowrap; }
.kr-badge--pending { background: rgba(217, 119, 6, .13); color: #d97706; }
.kr-badge--approved { background: rgba(22, 163, 74, .12); color: #16a34a; }
.kr-badge--rejected { background: rgba(220, 38, 38, .12); color: #dc2626; }
.kr-detail { display: grid; gap: 14px; }
.kr-shots { display: flex; flex-wrap: wrap; gap: 10px; }
.kr-shots figure { width: calc(50% - 5px); }
.kr-shots figure.kr-face { width: calc(25% - 8px); min-width: 110px; }
.kr-shots figure { margin: 0; display: grid; gap: 4px; }
.kr-shots img { width: 100%; aspect-ratio: 85.6 / 54; object-fit: cover; border-radius: 10px; cursor: zoom-in; border: 1px solid var(--hub-line, var(--color-border-default)); }
.kr-face img { aspect-ratio: 3 / 4; transform: scaleX(-1); }
.kr-shots figcaption { font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); }
.kr-data { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px 16px; padding: 12px 14px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.kr-data div { display: grid; gap: 2px; min-width: 0; }
.kr-data span { font-size: .74rem; color: var(--hub-muted, var(--color-body-subtle)); }
.kr-data b { font-weight: 600; overflow-wrap: anywhere; }
.kr-wide { grid-column: 1 / -1; }
.kr-note { margin: 0; padding: 10px 12px; border-radius: 10px; background: rgba(220, 38, 38, .08); color: #dc2626; font-size: .88rem; }
.kr-actions { display: flex; gap: 8px; }
.kr-viewer { display: grid; grid-template-rows: auto minmax(0, 1fr); gap: 10px; height: 100%; }
.kr-viewer__bar { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.kr-viewer__back { display: inline-flex; align-items: center; gap: 4px; padding: 7px 14px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .88rem; font-weight: 600; cursor: pointer; }
.kr-viewer__label { flex: 1; min-width: 0; font-size: .88rem; color: var(--hub-muted, var(--color-body-subtle)); }
.kr-viewer__tools { display: inline-flex; gap: 6px; margin-left: auto; }
@media (max-width: 560px) {
  .kr-viewer__label { order: 3; flex-basis: 100%; }
}
.kr-viewer__tools button { display: grid; place-items: center; width: 36px; height: 36px; border: 1px solid var(--color-border-default); border-radius: 10px; background: transparent; color: inherit; cursor: pointer; }
.kr-viewer :deep(svg) { display: inline-block !important; }
/* While a photo is open the dialog takes its full height and the photo takes all the room left in it. */
:global(.nova-modal__panel:has(.kr-viewer)) { height: min(calc(100dvh - 2rem), 980px); max-height: min(calc(100dvh - 2rem), 980px) !important; }
:global(.nova-modal__body:has(.kr-viewer)) { flex: 1 1 auto; min-height: 0; overflow: hidden; display: flex; flex-direction: column; }
:global(.nova-modal__body:has(.kr-viewer) > .kr-viewer) { flex: 1 1 auto; min-height: 0; }
/* The whole photo always fits the frame (owner, 2026-10-07: the card's lower half was cut off and could not be
   scrolled to). The stage is a size container: the photo box is the stage (or twice it when zoomed, scrolled in
   both directions), and a photo turned 90° swaps width and height so it still fits. */
.kr-viewer__stage { container-type: size; min-height: 220px; overflow: hidden; border-radius: 12px; background: #0b0f1c; }
.kr-viewer__frame { position: relative; width: 100cqw; height: 100cqh; }
.kr-viewer__frame img { position: absolute; top: 50%; left: 50%; width: 100%; height: 100%; object-fit: contain; cursor: zoom-in; transition: transform .2s ease; }
.kr-viewer__frame img.kr-viewer__img--side { width: 100cqh; height: 100cqw; }
.kr-viewer__stage--full { overflow: auto; overscroll-behavior: contain; touch-action: pan-x pan-y pinch-zoom; }
.kr-viewer__stage--full .kr-viewer__frame { width: 200cqw; height: 200cqh; }
.kr-viewer__stage--full .kr-viewer__frame img { cursor: zoom-out; }
.kr-viewer__stage--full .kr-viewer__frame img.kr-viewer__img--side { width: 200cqh; height: 200cqw; }
@media (max-width: 760px) {
  .kr-row { grid-template-columns: 44px minmax(0, 1fr) auto; }
  .kr-row > .kr-muted { display: none; }
  .kr-data { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
/* Phone (concept N05, 2026-10-11): tabs scroll, each file a card, photos swipe, decision buttons full width. */
@media (max-width: 767px) {
  .kr-search { max-width: none; }
  html .kr-search input, html.hub-astra .kr-search input { height: 48px; font-size: 16px !important; }
  .kr-tabs { flex-wrap: nowrap; overflow-x: auto; scrollbar-width: none; }
  .kr-tabs button { flex-shrink: 0; }
  .kr-list { gap: 0; padding: 4px 12px; border-radius: 22px; }
  .kr-row { grid-template-columns: 44px minmax(0, 1fr) auto; grid-template-areas: "img who badge" "img meta meta"; row-gap: 2px; padding: 12px 0; border-radius: 0; border-top: 1px solid var(--hub-line, var(--color-border-default)); }
  .kr-row:first-child { border-top: 0; }
  .kr-row > img, .kr-row > .kr-noimg { grid-area: img; }
  .kr-row > div { grid-area: who; }
  .kr-row > .kr-muted:nth-of-type(1) { grid-area: meta; }
  .kr-row > .kr-muted:nth-of-type(2) { display: none; }
  .kr-row > .kr-badge { grid-area: badge; font-size: .7rem; }
  .kr-shots { flex-wrap: nowrap; overflow-x: auto; scroll-snap-type: x mandatory; scrollbar-width: none; }
  .kr-shots figure, .kr-shots figure.kr-face { flex: 0 0 85%; width: auto; scroll-snap-align: center; }
  .kr-shots figure.kr-face { flex-basis: 45%; }
  .kr-data { grid-template-columns: minmax(0, 1fr); gap: 0; }
  .kr-data div { display: flex; justify-content: space-between; gap: 12px; padding: 8px 0; border-top: 1px solid var(--hub-line, var(--color-border-default)); }
  .kr-data div:first-child { border-top: 0; }
  .kr-data b { text-align: right; }
  .kr-actions { display: grid; grid-template-columns: 1fr 1fr; position: sticky; bottom: 0; padding: 10px 0 4px; background: var(--hub-card, var(--color-surface, #fff)); }
  .kr-actions :deep(button) { height: 48px; width: 100%; justify-content: center; }
}
</style>
