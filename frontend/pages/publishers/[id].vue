<script setup lang="ts">
import { movedPath } from "~/lib/routeMoves"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowLeft, Trash2, BadgeCheck, CircleAlert, Clock, IdCard, KeyRound, LogIn, LogOut, Mail, MonitorSmartphone, Pencil, ShieldAlert, Wallet, X } from "lucide-vue-next"
import { resendMemberMail } from "~/lib/memberMail"
import WithdrawForDialog from "~/components/payment/WithdrawForDialog.vue"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"
import { errorMessage } from "~/lib/feedback"
import { statusLabel, statusTone } from "~/lib/affiliate/present"
import { kycLabels } from "~/lib/memberColumns"
import { toast } from "~/stores/toast"
import { actionLabel, type Action } from "~/lib/ekyc"

// A member's page is about the person: who they are (numbers, role, line, groups), how to reach and pay them,
// their eKYC (photos for Admin / Sale Admin, who approve or ask for it again), their login and access history.
// Their affiliate numbers stay on the last tab.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Kyc = { user_id: string; status: string; id_number: string; full_name: string; date_of_birth: string; gender: string; address: string; issue_date: string; from_qr: boolean; note: string; submitted_at: number; reviewed_at: number; liveness?: { action: Action; at_ms: number; photo: boolean }[]; device?: string; ip?: string }
type Access = { event: string; method: string; path: string; ip: string; user_agent: string; at: string }
type View = {
  member: Record<string, string>
  login: { user_id: string; email: string; display_name: string; status: string; avatar_url?: string; joined_at: string; methods: string[]; last_login_at?: string; last_seen_at?: string } | null
  kyc: Kyc | null
  kyc_exempt?: boolean
  access: Access[]
  can_review: boolean
}
const id = computed(() => String(useRoute().params.id))
const { can } = useAccess()
// Rút tiền hộ from the member's own page (owner, 2026-11-30: "Thêm cái nút admin tự bấm rút tiền hộ user như bữa t bảo").
const { feature } = useFeatures()
const withdrawForOpen = ref(false)
const client = useQueryClient()
const key = computed(() => [`/api/v1/publishers/${id.value}/profile`])
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: View }>(`/api/v1/publishers/${id.value}/profile`) })
const view = computed(() => query.data.value?.data)
const m = computed(() => view.value?.member ?? {})
// Không trừ thuế TNCN (owner, 2026-10-19): the commission file then shows "Không trừ thuế" for this member and
// refuses a tax amount for them.
const taxBusy = ref(false)
async function setNoTax(on: boolean) {
  taxBusy.value = true
  try {
    await api(`/api/v1/publishers/${id.value}/no-tax`, { method: "PUT", body: { no_tax: on } })
    await client.invalidateQueries({ queryKey: key.value })
    toast({ tone: "success", title: on ? "Đã đánh dấu không trừ thuế TNCN" : "Đã bỏ đánh dấu không trừ thuế TNCN" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    taxBusy.value = false
  }
}
const tab = ref("profile")
// Phone (owner, 2026-10-12: no squeezed desktop): gradient header with the person and four sections as a switch.
const isPhone = usePhone()
const sections = computed(() => [["profile", "Hồ sơ"], ["kyc", "Định danh"], ...(can("publishers.manage") ? [["access", "Truy cập"]] : []), ["stats", "Hiệu suất"]] as [string, string][])
const editing = ref(false)
const danger = ref(false)
// For someone who lost their phone and recovery codes: switch their 2-step sign-in off (they set it up again themselves).
async function reset2FA() {
  if (!(await askConfirm({ kind: "danger", title: "Tắt xác thực 2 lớp của thành viên này và đăng xuất họ khỏi mọi thiết bị? Họ sẽ tự bật lại sau.", ok: "Tắt 2 lớp" }))) return
  try {
    await api(`/api/v1/publishers/${id.value}/2fa/reset`, { method: "POST", body: {} })
    toast({ tone: "success", title: "Đã tắt xác thực 2 lớp của thành viên" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thực hiện được") })
  }
}
// Quên mật khẩu mà không vào được email (owner, 2026-10-28): an Admin, after checking who is asking, makes a
// single-use 30-minute link and sends it to them (e.g. by Zalo); they choose the new password themselves.
async function makeResetLink() {
  if (!(await askConfirm({ kind: "key", title: "Tạo link đặt lại mật khẩu cho thành viên này? Chỉ làm khi đã xác minh đúng người (gọi điện, đối chiếu CCCD). Link dùng một lần, hết hạn sau 30 phút; link cũ (nếu có) hết hiệu lực.", ok: "Tạo link" }))) return
  try {
    const res = await api<{ data: { link: string; expires_at: string } }>(`/api/v1/publishers/${id.value}/reset-link`, { method: "POST", body: {} })
    const until = new Date(res.data.expires_at).toLocaleTimeString("vi-VN", { hour: "2-digit", minute: "2-digit" })
    const picked = await askText({ kind: "info", title: `Gửi link này cho thành viên (dùng được tới ${until}). Họ mở link và tự đặt mật khẩu mới.`, ok: "Chép link", input: { label: "Link đặt lại mật khẩu", value: res.data.link } })
    if (picked) {
      await navigator.clipboard.writeText(picked).then(() => toast({ tone: "success", title: "Đã chép link" }), () => toast({ tone: "error", title: "Không chép được, hãy bôi đen và chép tay" }))
    }
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tạo được link") })
  }
}
const error = computed(() => (query.error.value instanceof ApiError ? localizeMessage(query.error.value.message) : query.isError.value ? "Không mở được thành viên." : ""))

const dash = (v?: string) => (v ? v : "—")
const vnDay = (v?: string) => (v ? v.slice(0, 10).split("-").reverse().join("/") : "—")
const vnTime = (v?: string | number) => (v ? new Date(typeof v === "number" ? v * 1000 : v).toLocaleString("vi-VN") : "—")
const kycStatus = computed(() => {
  const s = view.value?.kyc?.status ?? "none"
  return view.value?.kyc_exempt && s !== "approved" && s !== "pending" ? "exempt" : s
})
const kycState = computed(() => kycLabels[kycStatus.value] ?? kycLabels.none!)
// Let this member in without identifying themselves (or take that back).
async function setExempt(exempt: boolean) {
  if (!view.value?.login) return
  if (exempt && !(await askConfirm({ kind: "warning", title: "Cho thành viên này dùng hệ thống mà không cần định danh? Có thể bỏ miễn bất cứ lúc nào.", ok: "Miễn định danh" }))) return
  busy.value = true
  try {
    await api(`/api/v1/tenant/kyc/${view.value.login.user_id}/exempt`, { method: "POST", body: { exempt, note: note.value } })
    await client.invalidateQueries({ queryKey: key.value })
    await client.invalidateQueries({ queryKey: ["/api/v1/publishers"] })
    toast({ tone: "success", title: exempt ? "Đã miễn định danh" : "Đã bỏ miễn định danh" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
const methodLabel: Record<string, string> = { password: "Mật khẩu", google: "Google", microsoft: "Microsoft", zalo: "Zalo", reset: "Đặt lại mật khẩu" }
const eventLabel = (a: Access) =>
  ({ login: `Đăng nhập${a.method ? ` · ${methodLabel[a.method] ?? a.method}` : ""}`, login_failed: "Đăng nhập sai mật khẩu", logout: "Đăng xuất", view: "Mở trang" })[a.event] ?? a.event
function device(ua: string) {
  if (!ua) return "—"
  const os = /iPhone|iPad/.test(ua) ? "iOS" : /Android/.test(ua) ? "Android" : /Windows/.test(ua) ? "Windows" : /Mac OS X/.test(ua) ? "macOS" : /Linux/.test(ua) ? "Linux" : ""
  const br = /Zalo/i.test(ua) ? "Zalo" : /Edg\//.test(ua) ? "Edge" : /CriOS|Chrome\//.test(ua) ? "Chrome" : /FxiOS|Firefox\//.test(ua) ? "Firefox" : /Safari\//.test(ua) ? "Safari" : ""
  return [br, os].filter(Boolean).join(" · ") || ua.slice(0, 40)
}
const pageName = (path: string) => {
  const map: Record<string, string> = { "/dashboard": "Tổng quan", "/campaigns": "Chiến dịch", "/tracking": "Tạo link", "/report/orders": "Đơn hàng", "/report/clicks": "Click", "/report/leads": "Lead", "/user_manager/members": "Thành viên", "/account": "Tài khoản", "/account/identity": "Định danh", "/account/payment": "Thanh toán", "/payment/commission": "Hoa hồng", "/payment/payouts": "Thanh toán hoa hồng", "/setting": "Cài đặt" }
  const bare = path.replace(/^\/app(?=\/|$)/, "") || "/" // history recorded before the /app prefix was dropped
  const p = movedPath(bare) ?? bare // …and before pages moved under their menu folder
  return map[p] ?? p
}
const accessFilter = ref<"all" | "login" | "view">("all")
const accessRows = computed(() => (view.value?.access ?? []).filter((a) => accessFilter.value === "all" || (accessFilter.value === "login" ? a.event !== "view" : a.event === "view")))
// Paged on phone and computer (owner, 2026-10-24: "Truy cập… k có phân trang").
const accessPager = usePager(accessRows, 20)
watch(accessFilter, () => accessPager.reset())

// eKYC actions (Admin / Sale Admin)
const note = ref("")
const busy = ref(false)
const zoom = ref("")
const escZoom = (e: KeyboardEvent) => { if (e.key === "Escape") zoom.value = "" }
onMounted(() => window.addEventListener("keydown", escZoom))
onBeforeUnmount(() => window.removeEventListener("keydown", escZoom))
const photo = (side: string) => `/api/v1/tenant/kyc/${view.value!.login!.user_id}/${side}?t=${view.value?.kyc?.submitted_at ?? 0}`
const shots = computed(() => [
  { side: "front", label: "Mặt trước", face: false },
  { side: "back", label: "Mặt sau", face: false },
  { side: "portrait", label: "Chân dung", face: true },
  ...(view.value?.kyc?.liveness ?? []).flatMap((st, i) => (st.photo ? [{ side: `step_${i}`, label: actionLabel[st.action] ?? st.action, face: true }] : [])),
])
async function kycAction(path: "review" | "request", body: Record<string, string>) {
  if (!view.value?.login) return
  busy.value = true
  try {
    await api(`/api/v1/tenant/kyc/${view.value.login.user_id}/${path}`, { method: "POST", body })
    await client.invalidateQueries({ queryKey: key.value })
    await client.invalidateQueries({ queryKey: ["/api/v1/publishers"] })
    toast({ tone: "success", title: path === "request" ? "Đã yêu cầu định danh lại" : body.decision === "approved" ? "Phê duyệt tài khoản thành công" : "Đã trả lại hồ sơ" })
    note.value = ""
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
function reject() {
  if (!note.value.trim()) return toast({ tone: "error", title: "Ghi lý do để người dùng làm lại cho đúng" })
  kycAction("review", { decision: "rejected", note: note.value })
}
</script>
<template>
  <div class="grid gap-4">
    <ErrorState v-if="error" :title="error" body="Thử tải lại trang." />
    <LoadingState v-else-if="query.isPending.value" />
    <div v-else-if="view && isPhone" class="mx-page pm">
      <MxHero :title="m.name || 'Thành viên'" fallback="/user_manager/members">
        <template #right><button v-if="can('publishers.manage')" type="button" class="mx-hero__btn" @click="editing = true"><Pencil :size="16" /> Sửa</button></template>
        <div class="pm-id">
          <UserAvatar :src="view.login?.avatar_url" :name="m.name" :size="56" />
          <div>
            <p>{{ m.email }}</p>
            <p v-if="m.phone">{{ m.phone }}</p>
            <div class="pm-chips">
              <span v-if="m.rd_code">{{ m.rd_code }}</span>
              <span v-if="m.role">{{ m.role }}</span>
              <span>{{ kycState.label }}</span>
              <span v-if="m.status !== 'approved'">{{ statusLabel(m.status) }}</span>
              <span v-if="view.login?.status === 'locked'">Đăng nhập bị khóa</span>
            </div>
          </div>
        </div>
        <nav class="mx-seg" aria-label="Mục">
          <button v-for="[k, l] in sections" :key="k" type="button" :aria-pressed="tab === k" @click="tab = k">{{ l }}</button>
        </nav>
      </MxHero>
      <div class="mx-body">
        <template v-if="tab === 'profile'">
          <div v-if="can('publishers.manage')" class="pm-acts">
            <button type="button" class="mx-btn mx-btn--soft mx-btn--sm" @click="resendMemberMail(id, String(m.name || m.email || ''))"><Mail :size="16" /> Gửi lại email</button>
            <button v-if="view.login" type="button" class="mx-btn mx-btn--soft mx-btn--sm" @click="reset2FA"><ShieldAlert :size="16" /> Tắt 2 lớp</button>
            <button v-if="view.login && can('members.manage')" type="button" class="mx-btn mx-btn--soft mx-btn--sm" @click="makeResetLink"><KeyRound :size="16" /> Link đặt lại mật khẩu</button>
            <button type="button" class="mx-btn mx-btn--danger mx-btn--sm" @click="danger = true"><Trash2 :size="16" /> {{ view.login?.status === "locked" ? "Mở khóa / xóa" : "Khóa / xóa" }}</button>
          </div>
          <section class="mx-card">
            <div class="mx-sect"><h2>Thông tin cá nhân</h2></div>
            <dl class="mx-dl pm-dl">
              <dt>Họ và tên</dt><dd>{{ dash(m.name) }}</dd>
              <dt>Ngày sinh</dt><dd>{{ vnDay(m.date_of_birth) }}</dd>
              <dt>Giới tính</dt><dd>{{ dash(view.kyc?.gender) }}</dd>
              <dt>Số CCCD</dt><dd>{{ dash(m.id_number) }}</dd>
              <dt>Ngày cấp</dt><dd>{{ vnDay(m.id_issue_date) }}</dd>
              <dt>Nơi cấp</dt><dd>{{ dash(m.id_issue_place) }}</dd>
              <dt>Thường trú</dt><dd>{{ dash(m.address) }}</dd>
            </dl>
          </section>
          <section class="mx-card">
            <div class="mx-sect"><h2>Liên hệ</h2></div>
            <a v-if="m.phone" :href="`tel:${m.phone}`" class="mx-row"><span class="mx-row__main"><b>{{ m.phone }}</b><small>Gọi điện</small></span></a>
            <a v-if="m.email" :href="`mailto:${m.email}`" class="mx-row"><span class="mx-row__main"><b>{{ m.email }}</b><small>Gửi email</small></span></a>
          </section>
          <section class="mx-card">
            <div class="mx-sect"><h2>Tổ chức</h2></div>
            <dl class="mx-dl pm-dl">
              <dt>Vai trò</dt><dd>{{ dash(m.role) }}</dd>
              <dt>Quản lý trực tiếp</dt><dd>{{ dash(m.manager_name) }}</dd>
              <dt>TeamLead</dt><dd>{{ dash(m.team_lead_name) }}</dd>
              <dt>AM</dt><dd>{{ dash(m.am_name) }}</dd>
              <dt>Kênh</dt><dd>{{ dash(m.channel) }}</dd>
              <dt>Vùng</dt><dd>{{ dash(m.region) }}</dd>
              <dt>Team</dt><dd>{{ dash(m.team) }}</dd>
              <dt>Ngày tham gia</dt><dd>{{ vnDay(m.created_at) }}</dd>
            </dl>
          </section>
          <section class="mx-card">
            <div class="mx-sect"><h2>Thanh toán</h2></div>
            <dl class="mx-dl pm-dl">
              <dt>Ngân hàng</dt><dd>{{ dash(m.bank_name) }}</dd>
              <dt>Số tài khoản</dt><dd>{{ dash(m.bank_account_number) }}</dd>
              <dt>Chủ tài khoản</dt><dd>{{ dash(m.bank_account_name) }}</dd>
              <dt>Mã số thuế</dt><dd>{{ dash(m.tax_code) }}</dd>
              <dt>Thuế TNCN</dt><dd><label class="pm-notax"><input type="checkbox" :checked="Boolean(m.no_tax)" :disabled="taxBusy || !can('payments.manage')" @change="setNoTax(($event.target as HTMLInputElement).checked)" /> Không trừ thuế</label></dd>
            </dl>
          </section>
          <section class="mx-card">
            <div class="mx-sect"><h2>Đăng nhập</h2></div>
            <dl v-if="view.login" class="mx-dl pm-dl">
              <dt>Cách đăng nhập</dt><dd>{{ view.login.methods.map((x) => methodLabel[x] ?? x).join(", ") || "—" }}</dd>
              <dt>Lần cuối</dt><dd>{{ vnTime(view.login.last_login_at) }}</dd>
              <dt>Hoạt động gần nhất</dt><dd>{{ vnTime(view.login.last_seen_at) }}</dd>
            </dl>
            <p v-else class="mx-note">Chưa có tài khoản đăng nhập.</p>
          </section>
        </template>

        <template v-else-if="tab === 'kyc'">
          <section class="mx-card pm-gap">
            <div class="mx-status">
              <span :style="{ color: kycState.tone, background: `color-mix(in srgb, ${kycState.tone} 14%, transparent)` }"><BadgeCheck v-if="view.kyc?.status === 'approved'" :size="22" /><Clock v-else-if="view.kyc?.status === 'pending'" :size="22" /><CircleAlert v-else :size="22" /></span>
              <div><b>{{ kycState.label }}</b><small v-if="view.kyc?.submitted_at">Gửi lúc {{ vnTime(view.kyc.submitted_at) }}</small></div>
            </div>
            <p v-if="!view.login" class="mx-note">Chưa có tài khoản đăng nhập nên chưa định danh được.</p>
            <p v-if="view.kyc?.note && view.kyc.status !== 'approved'" class="mx-alert">{{ view.kyc.status === "requested" ? "Nội dung yêu cầu" : "Lý do" }}: {{ view.kyc.note }}</p>
          </section>
          <template v-if="view.login && view.kyc && view.kyc.submitted_at">
            <div v-if="view.can_review" class="pm-shots">
              <figure v-for="s in shots" :key="s.side"><img :src="photo(s.side)" :alt="s.label" @click="zoom = photo(s.side)" /><figcaption>{{ s.label }}</figcaption></figure>
            </div>
            <p v-else class="mx-note">Ảnh định danh chỉ Admin và Sale Admin xem được.</p>
            <section class="mx-card">
              <dl class="mx-dl pm-dl">
                <dt>Số CCCD</dt><dd>{{ view.kyc.id_number }}</dd>
                <dt>Họ và tên</dt><dd>{{ view.kyc.full_name }}</dd>
                <dt>Ngày sinh</dt><dd>{{ vnDay(view.kyc.date_of_birth) }}</dd>
                <dt>Giới tính</dt><dd>{{ dash(view.kyc.gender) }}</dd>
                <dt>Ngày cấp</dt><dd>{{ vnDay(view.kyc.issue_date) }}</dd>
                <dt>Thường trú</dt><dd>{{ dash(view.kyc.address) }}</dd>
                <dt>Thiết bị gửi</dt><dd>{{ view.kyc.device ? device(view.kyc.device) : "—" }} · {{ view.kyc.ip || "—" }}</dd>
                <dt>Nguồn dữ liệu</dt><dd>{{ view.kyc.from_qr ? "Mã QR trên thẻ" : "Đọc chữ trên thẻ" }}</dd>
              </dl>
            </section>
          </template>
          <p v-else-if="view.login" class="mx-empty">Thành viên chưa gửi định danh.</p>
          <section v-if="view.login && view.can_review" class="mx-card pm-gap">
            <label class="mx-field"><span>Ghi chú (bắt buộc khi trả lại)</span><textarea v-model="note" rows="2" maxlength="500" placeholder="Ví dụ: ảnh mặt trước bị lóa, chụp lại giúp" /></label>
            <template v-if="view.kyc?.status === 'pending'">
              <button type="button" class="mx-btn" :disabled="busy" @click="kycAction('review', { decision: 'approved', note })"><BadgeCheck :size="18" /> Phê duyệt</button>
              <button type="button" class="mx-btn mx-btn--danger" :disabled="busy" @click="reject">Trả lại</button>
            </template>
            <button v-if="view.kyc?.status !== 'requested'" type="button" class="mx-btn mx-btn--ghost" :disabled="busy" @click="kycAction('request', { note })"><IdCard :size="18" /> Yêu cầu định danh lại</button>
            <button v-if="!view.kyc_exempt && view.kyc?.status !== 'approved'" type="button" class="mx-btn mx-btn--ghost" :disabled="busy" @click="setExempt(true)">Miễn định danh</button>
            <button v-if="view.kyc_exempt" type="button" class="mx-btn mx-btn--ghost" :disabled="busy" @click="setExempt(false)">Bỏ miễn định danh</button>
            <p class="mx-note">Yêu cầu định danh lại: lần tới mở hệ thống, người này phải làm lại eKYC. Miễn định danh: người này dùng luôn, không bị bắt định danh hay bổ sung tài khoản ngân hàng.</p>
          </section>
        </template>

        <template v-else-if="tab === 'access'">
          <div class="mx-chips">
            <button v-for="f in (['all', 'login', 'view'] as const)" :key="f" type="button" class="mx-chip" :aria-pressed="accessFilter === f" @click="accessFilter = f">{{ { all: "Tất cả", login: "Đăng nhập", view: "Trang đã mở" }[f] }}</button>
          </div>
          <section class="mx-card">
            <div v-for="(a, i) in accessPager.rows" :key="i" class="mx-row">
              <span class="mx-row__icon pm-ev" :class="`mv-ev--${a.event}`"><LogIn v-if="a.event === 'login'" :size="20" /><LogOut v-else-if="a.event === 'logout'" :size="20" /><ShieldAlert v-else-if="a.event === 'login_failed'" :size="20" /><MonitorSmartphone v-else :size="20" /></span>
              <span class="mx-row__main"><b>{{ a.event === "view" && a.path ? pageName(a.path) : eventLabel(a) }}</b><small>{{ vnTime(a.at) }} · {{ device(a.user_agent) }} · {{ a.ip || "—" }}</small></span>
            </div>
            <p v-if="!accessRows.length" class="mx-note">Chưa có lượt truy cập nào được ghi. Hệ thống bắt đầu ghi từ ngày 29/09/2026.</p>
          </section>
          <AuPager :pager="accessPager" />
        </template>

        <MemberStats v-else :id="id" :row="m" />
      </div>
      <MemberEditDialog v-if="editing" :id="id" @close="editing = false; query.refetch()" />
      <MemberDangerDialog v-model:open="danger" :id="id" :name="m.name ?? ''" :email="m.email ?? ''" :code="m.rd_code" :locked="view.login?.status === 'locked'" @deleted="navigateTo('/user_manager/members')" @changed="query.refetch()" />
      <div v-if="zoom" class="mv-zoom" @click="zoom = ''"><img :src="zoom" alt="" /><button type="button" aria-label="Đóng ảnh"><X :size="20" /></button></div>
    </div>
    <template v-else-if="view">
      <NuxtLink to="/user_manager/members" class="mv-back"><ArrowLeft :size="16" /> Thành viên</NuxtLink>
      <section class="nova-card mv-head">
        <UserAvatar :src="view.login?.avatar_url" :name="m.name" :size="72" />
        <div class="mv-id">
          <h1>{{ m.name }}</h1>
          <p>{{ m.email }}<template v-if="m.phone"> · {{ m.phone }}</template></p>
          <div class="mv-chips">
            <span class="mv-chip mv-mono">{{ dash(m.rd_code) }}</span>
            <span class="mv-chip mv-mono">{{ dash(m.uid_code) }}</span>
            <span class="mv-chip">{{ dash(m.role) }}</span>
            <span class="mv-chip" :class="`mv-chip--${m.status}`">Tài khoản: {{ statusLabel(m.status) }}</span>
            <span class="mv-chip" :style="{ color: kycState.tone, borderColor: 'currentColor' }"><IdCard :size="13" /> {{ kycState.label }}</span>
            <span v-if="view.login?.status === 'locked'" class="mv-chip" style="color: #dc2626; border-color: currentColor"><ShieldAlert :size="13" /> Đăng nhập bị khóa</span>
          </div>
        </div>
        <div class="mv-actions">
          <Button v-if="can('publishers.manage')" type="button" @click="editing = true"><Pencil :size="15" /> Sửa</Button>
          <Button v-if="feature('rut_tien_ho') && can('payments.manage')" type="button" variant="outline" @click="withdrawForOpen = true"><Wallet :size="15" /> Rút tiền hộ</Button>
          <Button v-if="can('publishers.manage')" type="button" variant="outline" @click="resendMemberMail(id, String(m.name || m.email || ''))"><Mail :size="15" /> Gửi lại email</Button>
          <Button v-if="can('publishers.manage') && view.login" type="button" variant="outline" @click="reset2FA"><ShieldAlert :size="15" /> Tắt 2 lớp</Button>
          <Button v-if="can('members.manage') && view.login" type="button" variant="outline" @click="makeResetLink"><KeyRound :size="15" /> Link đặt lại mật khẩu</Button>
          <Button v-if="can('publishers.manage')" type="button" variant="outline" class="mv-danger" @click="danger = true"><Trash2 :size="15" /> {{ view.login?.status === "locked" ? "Mở khóa / xóa" : "Khóa / xóa" }}</Button>
        </div>
      </section>
      <MemberEditDialog v-if="editing" :id="id" @close="editing = false; query.refetch()" />
      <MemberDangerDialog v-model:open="danger" :id="id" :name="m.name ?? ''" :email="m.email ?? ''" :code="m.rd_code" :locked="view.login?.status === 'locked'" @deleted="navigateTo('/user_manager/members')" @changed="query.refetch()" />
      <WithdrawForDialog v-if="withdrawForOpen" v-model:open="withdrawForOpen" :publisher-id="id" :name="String(m.name || '')" />

      <Tabs v-model="tab">
        <TabsList class="flex h-auto flex-wrap">
          <TabsTrigger value="profile">Tổng quan</TabsTrigger>
          <TabsTrigger value="kyc">Định danh</TabsTrigger>
          <TabsTrigger v-if="can('publishers.manage')" value="access">Lịch sử truy cập</TabsTrigger>
          <TabsTrigger value="stats">Hiệu suất</TabsTrigger>
        </TabsList>

        <TabsContent value="profile" class="mt-4">
          <div class="mv-layout">
            <section class="nova-card mv-main">
              <div class="mv-sec">
                <h2>Thông tin cá nhân</h2>
                <div class="mv-fields">
                  <div><span>Họ và tên</span><b>{{ dash(m.name) }}</b></div>
                  <div><span>Ngày sinh</span><b>{{ vnDay(m.date_of_birth) }}</b></div>
                  <div><span>Giới tính</span><b>{{ dash(view.kyc?.gender) }}</b></div>
                  <div><span>Số CCCD</span><b class="mv-mono">{{ dash(m.id_number) }}</b></div>
                  <div><span>Ngày cấp</span><b>{{ vnDay(m.id_issue_date) }}</b></div>
                  <div><span>Nơi cấp</span><b>{{ dash(m.id_issue_place) }}</b></div>
                  <div class="mv-wide"><span>Nơi thường trú</span><b>{{ dash(m.address) }}</b></div>
                </div>
              </div>
              <div class="mv-sec">
                <h2>Liên hệ</h2>
                <div class="mv-fields">
                  <div><span>Email</span><b>{{ dash(m.email) }}</b></div>
                  <div><span>Số điện thoại</span><b>{{ dash(m.phone) }}</b></div>
                </div>
              </div>
              <div class="mv-sec">
                <h2>Tổ chức</h2>
                <div class="mv-fields">
                  <div><span>Vai trò</span><b>{{ dash(m.role) }}</b></div>
                  <div><span>Quản lý trực tiếp</span><b>{{ dash(m.manager_name) }}</b></div>
                  <div><span>TeamLead</span><b>{{ dash(m.team_lead_name) }}</b></div>
                  <div><span>AM</span><b>{{ dash(m.am_name) }}</b></div>
                  <div><span>Kênh</span><b>{{ dash(m.channel) }}</b></div>
                  <div><span>Vùng</span><b>{{ dash(m.region) }}</b></div>
                  <div><span>Team</span><b>{{ dash(m.team) }}</b></div>
                  <div><span>Ngày tham gia</span><b>{{ vnDay(m.created_at) }}</b></div>
                </div>
              </div>
            </section>
            <aside class="mv-side">
              <section class="nova-card mv-sec">
                <h2>Định danh</h2>
                <p class="mv-kyc" :style="{ color: kycState.tone }"><IdCard :size="15" /> {{ kycState.label }}</p>
                <p v-if="view.kyc?.submitted_at" class="mv-muted">Gửi lúc {{ vnTime(view.kyc.submitted_at) }}</p>
                <button type="button" class="mv-link" @click="tab = 'kyc'">Xem hồ sơ định danh →</button>
              </section>
              <section class="nova-card mv-sec">
                <h2>Thanh toán</h2>
                <div class="mv-fields mv-fields--one">
                  <div><span>Ngân hàng</span><b>{{ dash(m.bank_name) }}</b></div>
                  <div><span>Số tài khoản</span><b class="mv-mono">{{ dash(m.bank_account_number) }}</b></div>
                  <div><span>Chủ tài khoản</span><b>{{ dash(m.bank_account_name) }}</b></div>
                  <div><span>Mã số thuế</span><b class="mv-mono">{{ dash(m.tax_code) }}</b></div>
                  <div><span>Thuế TNCN</span><label class="pm-notax"><input type="checkbox" :checked="Boolean(m.no_tax)" :disabled="taxBusy || !can('payments.manage')" @change="setNoTax(($event.target as HTMLInputElement).checked)" /> Không trừ thuế TNCN</label></div>
                </div>
              </section>
              <section class="nova-card mv-sec">
                <h2>Đăng nhập</h2>
                <div v-if="view.login" class="mv-fields mv-fields--one">
                  <div><span>Cách đăng nhập</span><b>{{ view.login.methods.map((x) => methodLabel[x] ?? x).join(", ") || "—" }}</b></div>
                  <div><span>Lần đăng nhập cuối</span><b>{{ vnTime(view.login.last_login_at) }}</b></div>
                  <div><span>Hoạt động gần nhất</span><b>{{ vnTime(view.login.last_seen_at) }}</b></div>
                </div>
                <p v-else class="mv-muted">Chưa có tài khoản đăng nhập.</p>
              </section>
            </aside>
          </div>
        </TabsContent>

        <TabsContent value="kyc" class="mt-4">
          <section class="nova-card mv-box">
            <div class="mv-kyc-head">
              <h2>Định danh (eKYC)</h2>
              <span class="mv-kyc" :style="{ color: kycState.tone }">
                <BadgeCheck v-if="view.kyc?.status === 'approved'" :size="15" /><Clock v-else-if="view.kyc?.status === 'pending'" :size="15" /><CircleAlert v-else :size="15" />
                {{ kycState.label }}
              </span>
            </div>
            <p v-if="!view.login" class="mv-muted">Chưa có tài khoản đăng nhập nên chưa định danh được.</p>
            <template v-else>
              <p v-if="view.kyc?.note && view.kyc.status !== 'approved'" class="mv-note">{{ view.kyc.status === "requested" ? "Nội dung yêu cầu" : "Lý do" }}: {{ view.kyc.note }}</p>
              <template v-if="view.kyc && view.kyc.submitted_at">
                <dl class="mv-dl3">
                  <dt>Số CCCD</dt><dd>{{ view.kyc.id_number }}</dd>
                  <dt>Họ và tên</dt><dd>{{ view.kyc.full_name }}</dd>
                  <dt>Ngày sinh</dt><dd>{{ vnDay(view.kyc.date_of_birth) }}</dd>
                  <dt>Giới tính</dt><dd>{{ dash(view.kyc.gender) }}</dd>
                  <dt>Ngày cấp</dt><dd>{{ vnDay(view.kyc.issue_date) }}</dd>
                  <dt>Thường trú</dt><dd>{{ dash(view.kyc.address) }}</dd>
                  <dt>Gửi lúc</dt><dd>{{ vnTime(view.kyc.submitted_at) }}</dd>
                  <dt>Thiết bị gửi</dt><dd>{{ view.kyc.device ? device(view.kyc.device) : "—" }} · {{ view.kyc.ip || "—" }}</dd>
                  <dt>Nguồn dữ liệu</dt><dd>{{ view.kyc.from_qr ? "Mã QR trên thẻ" : "Đọc chữ trên thẻ, người dùng xác nhận" }}</dd>
                </dl>
                <div v-if="view.can_review" class="mv-shots">
                  <figure v-for="s in shots" :key="s.side" :class="{ 'mv-face': s.face }">
                    <img :src="photo(s.side)" :alt="s.label" @click="zoom = photo(s.side)" />
                    <figcaption>{{ s.label }}</figcaption>
                  </figure>
                </div>
                <p v-else class="mv-muted">Ảnh định danh chỉ Admin và Sale Admin xem được.</p>
              </template>
              <p v-else class="mv-muted">Thành viên chưa gửi định danh.</p>
              <div v-if="view.can_review" class="mv-review">
                <Field label="Ghi chú (bắt buộc khi trả lại)"><Textarea v-model="note" rows="2" maxlength="500" placeholder="Ví dụ: ảnh mặt trước bị lóa, chụp lại giúp" /></Field>
                <div class="mv-review-actions">
                  <template v-if="view.kyc?.status === 'pending'">
                    <Button type="button" :disabled="busy" @click="kycAction('review', { decision: 'approved', note })"><BadgeCheck :size="15" /> Phê duyệt</Button>
                    <Button type="button" variant="outline" :disabled="busy" @click="reject">Trả lại</Button>
                  </template>
                  <Button v-if="view.kyc?.status !== 'requested'" type="button" variant="outline" :disabled="busy" @click="kycAction('request', { note })"><IdCard :size="15" /> Yêu cầu định danh lại</Button>
                  <Button v-if="!view.kyc_exempt && view.kyc?.status !== 'approved'" type="button" variant="outline" :disabled="busy" @click="setExempt(true)">Miễn định danh</Button>
                  <Button v-if="view.kyc_exempt" type="button" variant="outline" :disabled="busy" @click="setExempt(false)">Bỏ miễn định danh</Button>
                </div>
                <p class="mv-muted">Yêu cầu định danh lại: lần tới mở hệ thống, người này phải làm lại eKYC trước khi dùng tiếp. Miễn định danh: người này vào dùng luôn, không bị bắt định danh hay bổ sung tài khoản ngân hàng; yêu cầu định danh lại sẽ bỏ miễn.</p>
              </div>
            </template>
          </section>
        </TabsContent>

        <TabsContent value="access" class="mt-4">
          <section class="nova-card mv-box">
            <div class="mv-kyc-head">
              <h2>Lịch sử truy cập</h2>
              <div class="mv-seg">
                <button v-for="f in (['all', 'login', 'view'] as const)" :key="f" type="button" :aria-pressed="accessFilter === f" @click="accessFilter = f">{{ { all: "Tất cả", login: "Đăng nhập / đăng xuất", view: "Trang đã mở" }[f] }}</button>
              </div>
            </div>
            <p v-if="!accessRows.length" class="mv-muted">Chưa có lượt truy cập nào được ghi. Hệ thống bắt đầu ghi từ ngày 29/09/2026.</p>
            <div v-else class="nova-table-wrap">
              <table class="nova-table">
                <thead><tr><th>Thời gian</th><th>Hoạt động</th><th>Trang</th><th>IP</th><th>Thiết bị</th></tr></thead>
                <tbody>
                  <tr v-for="(a, i) in accessPager.rows" :key="i">
                    <td class="mv-nowrap">{{ vnTime(a.at) }}</td>
                    <td class="mv-nowrap">
                      <span class="mv-ev" :class="`mv-ev--${a.event}`">
                        <LogIn v-if="a.event === 'login'" :size="14" /><LogOut v-else-if="a.event === 'logout'" :size="14" /><ShieldAlert v-else-if="a.event === 'login_failed'" :size="14" /><MonitorSmartphone v-else :size="14" />
                        {{ eventLabel(a) }}
                      </span>
                    </td>
                    <td>{{ a.path ? pageName(a.path) : "—" }}</td>
                    <td class="mv-mono">{{ a.ip || "—" }}</td>
                    <td :title="a.user_agent">{{ device(a.user_agent) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <ListPager v-if="accessRows.length" :pager="accessPager" />
          </section>
        </TabsContent>

        <TabsContent value="stats" class="mt-4">
          <MemberStats :id="id" :row="m" />
        </TabsContent>
      </Tabs>
      <div v-if="zoom" class="mv-zoom" @click="zoom = ''"><img :src="zoom" alt="" /><button type="button" aria-label="Đóng ảnh" title="Đóng ảnh (Esc)"><X :size="20" /></button></div>
    </template>
  </div>
</template>
<style scoped>
.mv-back { display: inline-flex; align-items: center; gap: 6px; width: fit-content; font-size: .88rem; color: var(--hub-muted, var(--color-body-subtle)); text-decoration: none; }
.mv-back:hover { color: var(--hub-accent, var(--color-brand)); }
.mv-head { display: flex; flex-wrap: wrap; align-items: center; gap: 18px; }
.mv-avatar { flex: none; display: grid; place-items: center; width: 72px; height: 72px; border-radius: 50%; background: linear-gradient(135deg, var(--hub-accent, #6d4aff), color-mix(in srgb, var(--hub-accent, #6d4aff) 60%, #000)); color: #fff; font-size: 1.5rem; font-weight: 700; }
.mv-id { flex: 1; min-width: 0; display: grid; gap: 6px; }
.mv-id h1 { margin: 0; font-size: 1.5rem; font-weight: 700; color: var(--hub-text, var(--color-heading, #111827)) !important; }
.mv-id p { margin: 0; font-size: .9rem; color: var(--hub-muted, var(--color-body-subtle)); overflow-wrap: anywhere; }
.mv-mono { font-family: ui-monospace, monospace; }
.mv-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.mv-chip { display: inline-flex; align-items: center; gap: 5px; padding: 3px 10px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); font-size: .78rem; font-weight: 600; color: var(--hub-text, inherit); }
.mv-chip--approved { color: #16a34a; border-color: currentColor; }
.mv-chip--pending { color: #d97706; border-color: currentColor; }
.mv-chip--disabled { color: #dc2626; border-color: currentColor; }
.mv-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.mv-danger { color: #dc2626; border-color: rgba(220, 38, 38, .4); }
.mv-layout { display: grid; grid-template-columns: minmax(0, 2fr) minmax(280px, 1fr); gap: 14px; align-items: start; }
.mv-main { display: grid; gap: 0; padding: 0; }
.mv-main .mv-sec { padding: 18px 20px; }
.mv-main .mv-sec + .mv-sec { border-top: 1px solid var(--hub-line, var(--color-border-default)); }
.mv-side { display: grid; gap: 14px; }
.mv-sec { display: grid; gap: 12px; align-content: start; }
.mv-sec h2, .mv-box h2 { margin: 0; font-size: .8rem; font-weight: 700; letter-spacing: .06em; text-transform: uppercase; color: var(--hub-muted, var(--color-body-subtle)) !important; }
.mv-fields { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px 18px; }
.mv-fields--one { grid-template-columns: minmax(0, 1fr); gap: 10px; }
.mv-fields div { display: grid; gap: 3px; min-width: 0; }
.mv-fields span { font-size: .78rem; color: var(--hub-muted, var(--color-body-subtle)); }
.mv-fields b { font-weight: 600; font-size: .94rem; color: var(--hub-text, inherit); overflow-wrap: anywhere; }
.mv-wide { grid-column: 1 / -1; }
.mv-link { justify-self: start; padding: 0; border: 0; background: none; color: var(--hub-accent, var(--color-brand)); font: inherit; font-size: .88rem; font-weight: 600; cursor: pointer; }
.mv-kyc { display: inline-flex; align-items: center; gap: 6px; margin: 0; font-size: .92rem; font-weight: 600; }
.mv-box { display: grid; gap: 12px; align-content: start; }
.mv-box dl { display: grid; grid-template-columns: 140px minmax(0, 1fr); gap: 8px 12px; margin: 0; font-size: .9rem; }
.mv-box dt { color: var(--hub-muted, var(--color-body-subtle)); }
.mv-box dd { margin: 0; font-weight: 500; overflow-wrap: anywhere; }
.mv-box .mv-dl3 { grid-template-columns: 110px minmax(0, 1fr) 110px minmax(0, 1fr); }
@media (max-width: 960px) { .mv-layout { grid-template-columns: minmax(0, 1fr); } .mv-fields { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.mv-muted { margin: 0; font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.mv-note { margin: 0; padding: 10px 12px; border-radius: 10px; background: rgba(217, 119, 6, .08); color: #b45309; font-size: .88rem; }
.mv-kyc-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; }
.mv-shots { display: flex; flex-wrap: wrap; gap: 10px; }
.mv-shots figure { margin: 0; display: grid; gap: 4px; }
.mv-shots img { width: 220px; aspect-ratio: 85.6 / 54; object-fit: cover; border-radius: 10px; cursor: zoom-in; border: 1px solid var(--hub-line, var(--color-border-default)); }
.mv-face img { width: 120px; aspect-ratio: 3 / 4; transform: scaleX(-1); }
.mv-shots figcaption { font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); }
.mv-review { display: grid; gap: 8px; padding-top: 8px; border-top: 1px solid var(--hub-line, var(--color-border-default)); }
.mv-review-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.mv-seg { display: inline-flex; gap: 4px; padding: 3px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.mv-seg button { padding: 4px 12px; border: 0; border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .82rem; cursor: pointer; }
.mv-seg button[aria-pressed="true"] { background: var(--hub-accent, var(--color-brand)); color: #fff; }
.mv-nowrap { white-space: nowrap; }
.mv-ev { display: inline-flex; align-items: center; gap: 6px; }
.mv-ev--login { color: #16a34a; }
.mv-ev--login_failed { color: #dc2626; }
.mv-ev--logout { color: var(--hub-muted, #6b7280); }
.mv-zoom { position: fixed; inset: 0; z-index: 900; display: grid; place-items: center; padding: 24px; background: rgba(5, 8, 20, .82); cursor: zoom-out; }
.mv-zoom img { max-width: calc(100vw - 48px); max-height: calc(100vh - 96px); object-fit: contain; border-radius: 12px; }
.mv-zoom button { position: fixed; top: 16px; right: 16px; z-index: 1; display: grid; place-items: center; width: 44px; height: 44px; border: 0; border-radius: 50%; background: rgba(255, 255, 255, .9); color: #111; cursor: pointer; box-shadow: 0 4px 14px rgba(0, 0, 0, .3); }
@media (max-width: 760px) { .mv-box .mv-dl3 { grid-template-columns: 110px minmax(0, 1fr); } }
/* Phone (concept N04, 2026-10-11): gradient head card, actions in a grid, tabs that scroll, one field per row. */
@media (max-width: 767px) {
  .mv-back { display: none; }
  .mv-head { flex-direction: column; align-items: stretch; gap: 12px; padding: 18px; border: 0; border-radius: 24px; background: var(--mx-grad, linear-gradient(135deg, #6a4bff, #a24bff 55%, #ff6fa8)); color: #fff; }
  .mv-head > :first-child { align-self: center; }
  .mv-id { text-align: center; justify-items: center; }
  .mv-id h1 { color: #fff !important; font-size: 1.3rem; }
  .mv-id p { color: rgba(255, 255, 255, .85); }
  .mv-chips { justify-content: center; }
  .mv-chip { color: #fff !important; border-color: rgba(255, 255, 255, .45) !important; background: rgba(255, 255, 255, .12); }
  .mv-actions { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
  .mv-actions :deep(button) { width: 100%; height: 42px; justify-content: center; background: rgba(255, 255, 255, .18) !important; color: #fff !important; border-color: transparent !important; }
  :deep([role="tablist"]) { flex-wrap: nowrap !important; overflow-x: auto; scrollbar-width: none; }
  :deep([role="tablist"] > *) { flex-shrink: 0; }
  .mv-main .mv-sec { padding: 14px 16px; }
  .mv-fields { grid-template-columns: minmax(0, 1fr) !important; gap: 0; }
  .mv-fields div { display: flex; justify-content: space-between; gap: 12px; padding: 9px 0; border-top: 1px solid var(--hub-line, var(--color-border-default)); }
  .mv-fields div:first-child { border-top: 0; }
  .mv-fields b { text-align: right; }
  .mv-box dl, .mv-box .mv-dl3 { grid-template-columns: auto minmax(0, 1fr); }
  .mv-box dd { text-align: right; }
  .mv-shots img { width: 100%; }
}
/* Phone layout */
.pm-id { display: flex; gap: 12px; align-items: center; margin-top: 12px; }
.pm-id > div { min-width: 0; }
.pm-id p { margin: 0; font-size: 13.5px; color: rgba(255, 255, 255, .9); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pm-chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; }
.pm-chips span { height: 22px; padding: 0 8px; border-radius: 7px; background: rgba(255, 255, 255, .2); font-size: 11.5px; font-weight: 700; display: inline-flex; align-items: center; }
.pm-acts { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.pm-acts > :last-child:nth-child(odd) { grid-column: 1 / -1; }
.pm-dl { margin-top: 10px; }
.pm-dl dd { word-break: normal; overflow-wrap: anywhere; }
.pm-gap { gap: 12px; }
.pm-shots { display: flex; gap: 10px; overflow-x: auto; margin: 0 -16px; padding: 0 16px 4px; scroll-snap-type: x mandatory; scrollbar-width: none; }
.pm-shots figure { flex: 0 0 78%; margin: 0; scroll-snap-align: start; }
.pm-shots img { width: 100%; aspect-ratio: 1.58; object-fit: cover; border-radius: 16px; background: var(--mx-line); }
.pm-shots figcaption { margin-top: 4px; font-size: 12px; color: var(--mx-muted); text-align: center; }
.pm-ev { color: var(--mx-blue); background: var(--mx-blue-t); }
.pm-ev.mv-ev--login { color: var(--mx-green); background: var(--mx-green-t); }
.pm-ev.mv-ev--login_failed { color: var(--mx-red); background: var(--mx-red-t); }
.pm-ev.mv-ev--logout { color: var(--mx-muted); background: color-mix(in srgb, var(--mx-muted) 12%, transparent); }
.pm-more { margin-top: 10px; align-self: center; }
.pm-notax { display: inline-flex; align-items: center; gap: 8px; font-weight: 600; cursor: pointer; }
</style>
