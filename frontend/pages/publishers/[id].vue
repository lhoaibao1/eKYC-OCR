<script setup lang="ts">
import { movedPath } from "~/lib/routeMoves"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowLeft, Trash2, BadgeCheck, CircleAlert, Clock, IdCard, LogIn, LogOut, Mail, MonitorSmartphone, Pencil, ShieldAlert, X } from "lucide-vue-next"
import { resendMemberMail } from "~/lib/memberMail"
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
const client = useQueryClient()
const key = computed(() => [`/api/v1/publishers/${id.value}/profile`])
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: View }>(`/api/v1/publishers/${id.value}/profile`) })
const view = computed(() => query.data.value?.data)
const m = computed(() => view.value?.member ?? {})
const tab = ref("profile")
const editing = ref(false)
const danger = ref(false)
// For someone who lost their phone and recovery codes: switch their 2-step sign-in off (they set it up again themselves).
async function reset2FA() {
  if (!window.confirm("Tắt xác thực 2 lớp của thành viên này và đăng xuất họ khỏi mọi thiết bị? Họ sẽ tự bật lại sau.")) return
  try {
    await api(`/api/v1/publishers/${id.value}/2fa/reset`, { method: "POST", body: {} })
    toast({ tone: "success", title: "Đã tắt xác thực 2 lớp của thành viên" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thực hiện được") })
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
  if (exempt && !window.confirm("Cho thành viên này dùng hệ thống mà không cần định danh? Có thể bỏ miễn bất cứ lúc nào.")) return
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
          <Button v-if="can('publishers.manage')" type="button" variant="outline" @click="resendMemberMail(id, String(m.name || m.email || ''))"><Mail :size="15" /> Gửi lại email</Button>
          <Button v-if="can('publishers.manage') && view.login" type="button" variant="outline" @click="reset2FA"><ShieldAlert :size="15" /> Tắt 2 lớp</Button>
          <Button v-if="can('publishers.manage')" type="button" variant="outline" class="mv-danger" @click="danger = true"><Trash2 :size="15" /> {{ view.login?.status === "locked" ? "Mở khóa / xóa" : "Khóa / xóa" }}</Button>
        </div>
      </section>
      <MemberEditDialog v-if="editing" :id="id" @close="editing = false; query.refetch()" />
      <MemberDangerDialog v-model:open="danger" :id="id" :name="m.name ?? ''" :email="m.email ?? ''" :code="m.rd_code" :locked="view.login?.status === 'locked'" @deleted="navigateTo('/user_manager/members')" @changed="query.refetch()" />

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
                  <tr v-for="(a, i) in accessRows" :key="i">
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
</style>
