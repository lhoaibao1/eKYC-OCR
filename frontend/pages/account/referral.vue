<script setup lang="ts">
import { keepPreviousData, useQuery } from "@tanstack/vue-query"
import { Check, Copy, ExternalLink, Gift, Share2, UserRound, Users } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { toast } from "~/stores/toast"
import { formatMinor } from "~/lib/format/money"
import { formatStamp } from "~/lib/format/date"
import { campaignPath } from "~/composables/useCampaignCode"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const tenant = useTenantStore()
if (tenant.loaded && !tenant.context?.can_refer) await navigateTo("/menu", { replace: true })
type Person = { name: string; email: string }
// Mời CTV = the campaign MOI-CTV (owner, 2026-11-07): the tiers are its commission table, the reward is an order.
type Tier = { label: string; from_minor: number; to_minor: number; amount_minor: number }
type Reward = { active: boolean; campaign: { id: string; code: string; name: string; status: string } | null; tiers: Tier[]; start: string | null }
type Referral = { code: string; invite: string; link: string; manager: Person | null; referred: Person[]; referred_total?: number; signup_open: boolean; can_refer: boolean; reward?: Reward | null }
const query = useQuery({ queryKey: ["/api/v1/tenant/account/referral"], enabled: () => Boolean(tenant.context?.can_refer), queryFn: () => api<{ data: Referral }>("/api/v1/tenant/account/referral") })
const data = computed(() => query.data.value?.data)
// The code on the link and on screen is the employee code (owner, 2026-11-07: "link phải là mã chứ sao lại là token");
// the random invite code only remains for members without one, and old CTV… links still work on the server.
const refCode = computed(() => data.value?.code || data.value?.invite || "")
// Link mời CTV (owner, 2026-10-28; employee code since 2026-11-07): whoever signs up through it lands in this line.

// Mời CTV (owner, 2026-11-07; release item moi_ctv_thuong): every member role invites; the campaign's tier table
// (read-only) and the people I invited (paged on the server) with where each one stands — once the invitee is
// verified and has a first disbursed order, I get one order on the Mời CTV campaign. Off = the page as it was.
const { feature } = useFeatures()
const rewardOn = computed(() => feature("moi_ctv_thuong"))
const reward = computed(() => (rewardOn.value ? data.value?.reward ?? null : null))
// TeamLead / AM: the invitee joins their own team; other roles: the invitee joins their manager's team (HOD or no
// manager: the admin places them).
const role = computed(() => tenant.context?.role_code ?? "")
const ownTeam = computed(() => role.value === "team_lead" || role.value === "am")
const whereText = computed(() => (ownTeam.value ? "Người đăng ký qua link của bạn vào thẳng nhóm của bạn" : data.value?.manager && role.value !== "hod" ? `Người được mời sẽ vào nhóm của quản lý bạn (${data.value.manager.name})` : "Người được mời sẽ được quản trị viên xếp nhóm"))
type PersonRow = {
  member_id: string; name: string; email: string; code: string; joined_at: string
  status: "not_eligible" | "kyc_none" | "kyc_pending" | "waiting_order" | "ordered" | string
  order_id: string | null; order_code: string; order_status: string; order_state: "approved" | "pending" | "cancelled" | ""
  commission: number; source_order_code: string; source_amount: number; ordered_at: string | null
}
type People = { items: PersonRow[]; total: number; page: number; page_size: number; program: Reward | null; earned: number }
const page = ref(1)
const size = ref(10)
const people = useQuery({
  queryKey: computed(() => ["/api/v1/tenant/account/referral/people", page.value, size.value]),
  enabled: () => rewardOn.value && Boolean(tenant.context?.can_refer),
  placeholderData: keepPreviousData,
  queryFn: () => api<{ data: People }>(`/api/v1/tenant/account/referral/people?page=${page.value}&page_size=${size.value}`),
})
const peopleData = computed(() => people.data.value?.data)
const pager = reactive({
  total: computed(() => peopleData.value?.total ?? 0),
  size,
  bar: computed(() => {
    const t = peopleData.value?.total ?? 0
    return { start: t ? (page.value - 1) * size.value + 1 : 0, end: Math.min(t, page.value * size.value), total: t, pageSize: size.value, canPrevious: page.value > 1, canNext: page.value * size.value < t }
  }),
  prev: () => { page.value = Math.max(1, page.value - 1) },
  next: () => { page.value += 1 },
  setSize: (n: number) => { size.value = n; page.value = 1 },
})
const statusLabel: Record<string, string> = {
  not_eligible: "Không áp dụng (đăng ký trước chương trình)", kyc_none: "Chưa định danh", kyc_pending: "Chờ duyệt định danh", waiting_order: "Chờ đơn giải ngân",
}
function statusText(p: PersonRow) {
  if (p.status !== "ordered") return statusLabel[p.status] || p.status
  if (p.order_state === "approved") return `Đã lên đơn · Đã duyệt ${formatMinor(p.commission)}`
  if (p.order_state === "cancelled") return "Đã lên đơn · Đã huỷ"
  return p.order_status === "hold" ? "Đã lên đơn · Tạm giữ" : "Đã lên đơn · Chờ duyệt"
}
function statusTone(p: PersonRow) {
  if (p.status === "ordered") return p.order_state === "approved" ? "ok" : p.order_state === "cancelled" ? "bad" : "warn"
  return p.status === "waiting_order" || p.status === "kyc_pending" ? "info" : "muted"
}
// The order opens in Đơn hàng searched by its code (the list takes ?q= once, like HubSearch).
const orderLink = (p: PersonRow) => `/report/orders?q=${encodeURIComponent(p.order_code)}`
const dots = (n: number) => n.toLocaleString("vi-VN")
const tierRange = (t: Tier) => (t.to_minor ? `${dots(t.from_minor)} – ${dots(t.to_minor)} đ` : `Từ ${dots(t.from_minor)} đ trở lên`)
const campaignLink = computed(() => (reward.value?.campaign ? campaignPath({ id: reward.value.campaign.id, slug: reward.value.campaign.code }) : ""))
const programNote = computed(() => {
  const r = reward.value
  if (!r?.campaign) return "Chưa có chiến dịch Mời CTV — quản trị viên chưa mở chương trình."
  if (!r.tiers.length) return "Chưa áp dụng — quản trị viên chưa nhập bảng hoa hồng của chiến dịch Mời CTV."
  if (!r.active) return "Chiến dịch Mời CTV đang tạm dừng — chưa lên đơn mới."
  return ""
})
const day = (v?: string | null) => (v ? new Date(v).toLocaleDateString("vi-VN", { timeZone: "Asia/Ho_Chi_Minh" }) : "")

const copied = ref("")
// Phone (concept M6, 2026-10-11).
const phone = usePhone()
const canShare = typeof navigator !== "undefined" && "share" in navigator
function shareLink() {
  if (data.value?.link) navigator.share({ title: "Mời bạn làm CTV 3RDHub", text: "Đăng ký làm cộng tác viên qua link này:", url: data.value.link }).catch(() => {})
}
async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = text
    setTimeout(() => (copied.value = copied.value === text ? "" : copied.value), 1600)
  } catch {
    toast({ tone: "error", title: "Không chép được, hãy bôi đen và chép tay" })
  }
}
</script>
<template>
  <div v-if="phone" class="mx-page">
    <MxHero title="Mời CTV" :sub="rewardOn ? whereText : 'Người đăng ký qua link của bạn vào thẳng nhánh của bạn'" fallback="/account" />
    <div class="mx-body">
      <template v-if="data">
        <p v-if="!data.can_refer && !rewardOn" class="mx-alert">Mã của bạn chỉ dùng để giới thiệu khi bạn là TeamLead hoặc AM.</p>
        <section class="rf-card">
          <small>{{ rewardOn ? "Link mời CTV — ai đăng ký qua link được tính là bạn mời" : "Link mời CTV — người đăng ký qua link vào thẳng nhánh của bạn" }}</small>
          <strong>{{ refCode }}</strong>
          <div class="rf-acts">
            <button type="button" @click="copy(data.link || refCode)"><component :is="copied ? Check : Copy" :size="16" /> {{ copied ? "Đã chép" : data.link ? "Chép link" : "Chép mã" }}</button>
            <button v-if="canShare && data.link" type="button" class="rf-share" @click="shareLink"><Share2 :size="16" /> Chia sẻ</button>
          </div>
          <small v-if="data.link" class="rf-url">{{ data.link }}</small>
          <small v-else>Chưa mở đăng ký tài khoản nên chưa có link; người mới vẫn nhập được mã khi đăng ký sau này.</small>
          <small>Người mới cũng có thể tự nhập mã {{ refCode }} khi đăng ký.</small>
          <small v-if="data.link && !data.signup_open">Đăng ký đang tắt, link chỉ dùng được khi quản trị viên mở lại.</small>
        </section>
        <section class="mx-card">
          <small class="rf-label">Người quản lý bạn</small>
          <div v-if="data.manager" class="mx-row rf-first"><span class="mx-row__icon rf-av">{{ data.manager.name.slice(0, 2).toUpperCase() }}</span><span class="mx-row__main"><b>{{ data.manager.name }}</b><small>{{ data.manager.email }}</small></span></div>
          <p v-else class="mx-note">Chưa có.</p>
        </section>
        <section v-if="reward" class="mx-card rf-reward">
          <div class="mx-sect"><h2><Gift :size="18" /> Hoa hồng Mời CTV</h2><b v-if="peopleData?.earned" class="rf-count">Đã duyệt {{ formatMinor(peopleData.earned) }}</b></div>
          <p class="mx-note">Người được mời định danh xong và có đơn giải ngân đầu tiên thì bạn được lên <b>1 đơn</b> chiến dịch Mời CTV, hoa hồng theo giá trị đơn đó. Tiền trả qua đối soát như mọi hoa hồng.</p>
          <div v-for="(t, i) in reward.tiers" :key="i" class="mx-row" :class="{ 'rf-first': i === 0 }"><span class="mx-row__main"><b>{{ t.label }}</b><small>{{ t.to_minor ? `Đơn ${tierRange(t)}` : `Đơn từ ${dots(t.from_minor)} đ trở lên` }}</small></span><span class="mx-money mx-money--plus">+{{ formatMinor(t.amount_minor) }}</span></div>
          <p v-if="programNote" class="mx-alert">{{ programNote }}</p>
          <NuxtLink v-if="campaignLink" :to="campaignLink" class="rf-camp"><ExternalLink :size="15" /> Xem chiến dịch {{ reward.campaign?.name }}</NuxtLink>
        </section>
        <section v-if="reward" class="mx-card">
          <div class="mx-sect"><h2>Bạn đã mời</h2><b class="rf-count">{{ peopleData?.total ?? 0 }} người</b></div>
          <div v-for="(p, i) in peopleData?.items ?? []" :key="p.member_id" class="mx-row" :class="{ 'rf-first': i === 0 }">
            <span class="mx-row__icon rf-av">{{ (p.name || p.email).slice(0, 2).toUpperCase() }}</span>
            <span class="mx-row__main"><b>{{ p.name || p.email }}</b><small>{{ [p.code, day(p.joined_at)].filter(Boolean).join(" · ") }}</small><NuxtLink v-if="p.order_code" :to="orderLink(p)" class="rf-order">Đơn {{ p.order_code }}</NuxtLink></span>
            <span class="rf-pill" :class="`rf-pill--${statusTone(p)}`">{{ statusText(p) }}</span>
          </div>
          <p v-if="peopleData && !peopleData.items.length" class="mx-note">Chưa có ai.</p>
          <AuPager :pager="pager" />
        </section>
        <section v-else class="mx-card">
          <div class="mx-sect"><h2>Bạn đã giới thiệu</h2><b class="rf-count">{{ data.referred.length }} người</b></div>
          <div v-for="(p, i) in data.referred" :key="p.email" class="mx-row" :class="{ 'rf-first': i === 0 }"><span class="mx-row__icon rf-av">{{ p.name.slice(0, 2).toUpperCase() }}</span><span class="mx-row__main"><b>{{ p.name }}</b><small>{{ p.email }}</small></span></div>
          <p v-if="!data.referred.length" class="mx-note">Chưa có ai.</p>
        </section>
      </template>
    </div>
  </div>
  <div v-else class="grid gap-4">
    <PageHeader eyebrow="Tài khoản" title="Mời CTV" :description="rewardOn ? `Link mời CTV của bạn. ${whereText}.` : 'Link mời CTV của bạn. Người đăng ký qua link hoặc nhập mã sẽ do bạn quản lý.'" />
    <AccountNav />
    <LoadingState v-if="query.isPending.value" />
    <template v-else-if="data">
      <p v-if="!data.can_refer && !rewardOn" class="nova-card ref-warn">Mã của bạn chỉ dùng để giới thiệu khi bạn là <b>TeamLead</b> hoặc <b>AM</b>. Người đăng ký nhập mã của vai trò khác sẽ bị báo mã không đúng.</p>
      <section class="nova-card ref-hero">
        <div class="ref-code">
          <small>Mã mời CTV</small>
          <strong>{{ refCode }}</strong>
          <button type="button" class="ref-btn" @click="copy(refCode)">
            <component :is="copied === refCode ? Check : Copy" :size="15" /> {{ copied === refCode ? "Đã chép" : "Chép mã" }}
          </button>
          <small>Người mới đăng ký qua link hoặc tự nhập mã này.</small>
        </div>
        <div class="ref-link">
          <small>{{ rewardOn ? "Link mời CTV — ai đăng ký qua link này (email, Google hay Microsoft) đều được tính là bạn mời" : "Link mời CTV — ai đăng ký qua link này (email, Google hay Microsoft) đều vào thẳng nhánh của bạn" }}</small>
          <template v-if="data.link">
            <code>{{ data.link }}</code>
            <button type="button" class="ref-btn ref-btn--primary" @click="copy(data.link)">
              <component :is="copied === data.link ? Check : Copy" :size="15" /> {{ copied === data.link ? "Đã chép" : "Chép link" }}
            </button>
          </template>
          <p v-else class="ref-muted">Chưa mở đăng ký tài khoản, nên chưa có link. Người mới vẫn nhập được mã khi đăng ký sau này.</p>
          <p v-if="data.link && !data.signup_open" class="ref-muted">Đăng ký đang tắt, link chỉ dùng được khi quản trị viên mở lại.</p>
        </div>
      </section>

      <div class="ref-grid">
        <section class="nova-card">
          <h2 class="ref-title"><UserRound :size="17" /> Người quản lý bạn</h2>
          <p v-if="data.manager" class="ref-person"><b>{{ data.manager.name }}</b><span>{{ data.manager.email }}</span></p>
          <p v-else class="ref-muted">Chưa có.</p>
        </section>
        <section v-if="reward" class="nova-card">
          <h2 class="ref-title"><Gift :size="17" /> Hoa hồng Mời CTV <span v-if="peopleData?.earned" class="ref-count">Đã duyệt {{ formatMinor(peopleData.earned) }}</span></h2>
          <p class="ref-muted">Người được mời định danh (eKYC) xong và có đơn giải ngân đầu tiên thì bạn được lên <b>1 đơn</b> chiến dịch Mời CTV, hoa hồng theo giá trị đơn đó. Tiền trả qua đối soát như mọi hoa hồng.</p>
          <table v-if="reward.tiers.length" class="ref-tiers">
            <thead><tr><th>Bậc</th><th>Giá trị đơn giải ngân đầu tiên</th><th class="num">Hoa hồng</th></tr></thead>
            <tbody><tr v-for="(t, i) in reward.tiers" :key="i"><td>{{ t.label }}</td><td>{{ tierRange(t) }}</td><td class="num"><b>{{ formatMinor(t.amount_minor) }}</b></td></tr></tbody>
          </table>
          <p v-if="programNote" class="ref-warn ref-warn--inline">{{ programNote }}</p>
          <NuxtLink v-if="campaignLink" :to="campaignLink" class="ref-btn ref-camp"><ExternalLink :size="15" /> Xem chiến dịch {{ reward.campaign?.name }}</NuxtLink>
        </section>
        <section v-if="reward" class="nova-card ref-wide">
          <h2 class="ref-title"><Users :size="17" /> Bạn đã mời <span class="ref-count">{{ peopleData?.total ?? 0 }}</span></h2>
          <table v-if="peopleData?.items.length" class="ref-tiers ref-people">
            <thead><tr><th>Người được mời</th><th>Ngày đăng ký</th><th>Trạng thái</th><th>Đơn Mời CTV</th><th>Đơn giải ngân đầu tiên</th><th class="num">Hoa hồng</th></tr></thead>
            <tbody>
              <tr v-for="p in peopleData.items" :key="p.member_id">
                <td><b>{{ p.name || p.email }}</b><small>{{ [p.code, p.email].filter(Boolean).join(" · ") }}</small></td>
                <td>{{ day(p.joined_at) }}</td>
                <td><span class="rf-pill" :class="`rf-pill--${statusTone(p)}`">{{ statusText(p) }}</span></td>
                <td><NuxtLink v-if="p.order_code" :to="orderLink(p)" class="ref-order">{{ p.order_code }}</NuxtLink><span v-else class="ref-muted">—</span><small v-if="p.ordered_at">{{ formatStamp(p.ordered_at) }}</small></td>
                <td><template v-if="p.source_order_code">{{ p.source_order_code }}<small v-if="p.source_amount">{{ formatMinor(p.source_amount) }}</small></template><span v-else class="ref-muted">—</span></td>
                <td class="num"><b v-if="p.order_state === 'approved' && p.commission">{{ formatMinor(p.commission) }}</b><span v-else class="ref-muted">—</span></td>
              </tr>
            </tbody>
          </table>
          <p v-else-if="peopleData" class="ref-muted">Chưa có ai đăng ký qua link của bạn.</p>
          <ListPager :pager="pager" />
        </section>
        <section v-else class="nova-card">
          <h2 class="ref-title"><Users :size="17" /> Bạn đã giới thiệu <span class="ref-count">{{ data.referred.length }}</span></h2>
          <ul v-if="data.referred.length" class="ref-list">
            <li v-for="p in data.referred" :key="p.email" class="ref-person"><b>{{ p.name }}</b><span>{{ p.email }}</span></li>
          </ul>
          <p v-else class="ref-muted">Chưa có ai.</p>
        </section>
      </div>
    </template>
  </div>
</template>
<style scoped>
.rf-card { display: flex; flex-direction: column; gap: 10px; padding: 18px; border-radius: 24px; background: linear-gradient(135deg, #1e1452, #6a4bff); color: #fff; }
.rf-card small { font-size: 12px; opacity: .8; }
.rf-card strong { font-size: 30px; letter-spacing: .08em; font-weight: 900; }
.rf-url { overflow-wrap: anywhere; }
.rf-new { align-self: flex-start; display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border: 1px solid rgba(255, 255, 255, .35); border-radius: 999px; background: transparent; color: #fff; font: inherit; font-size: 12.5px; font-weight: 700; cursor: pointer; }
.rf-acts { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); gap: 8px; }
.rf-acts button { display: inline-flex; align-items: center; justify-content: center; gap: 6px; height: 44px; border: 0; border-radius: 13px; background: rgba(255, 255, 255, .18); color: #fff; font: inherit; font-size: 13.5px; font-weight: 800; cursor: pointer; }
.rf-acts .rf-share { background: #fff; color: #6a4bff; }
.rf-label { font-size: 12px; color: var(--mx-muted); }
.rf-first { border-top: 0; }
.rf-av { background: var(--mx-violet-t); color: var(--mx-violet); font-size: 12px; font-weight: 800; }
.rf-count { font-size: 13px; color: var(--mx-violet); }
.ref-hero { display: grid; grid-template-columns: minmax(220px, 280px) minmax(0, 1fr); gap: 20px; align-items: stretch; }
.ref-code, .ref-link { display: grid; gap: 8px; align-content: start; }
.ref-code { padding: 16px; border-radius: 14px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 8%, transparent); border: 1px dashed color-mix(in srgb, var(--hub-accent, #6d4aff) 40%, transparent); }
.ref-code small, .ref-link small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .8rem; }
.ref-code strong { font-size: 1.9rem; letter-spacing: .14em; font-family: ui-monospace, monospace; color: var(--hub-accent, var(--color-brand)); }
.ref-link code { padding: 10px 12px; border-radius: 10px; background: color-mix(in srgb, currentColor 5%, transparent); overflow-wrap: anywhere; font-size: .88rem; }
.ref-btn {
  justify-self: start; display: inline-flex; align-items: center; gap: 6px; padding: 7px 14px; border-radius: 999px; cursor: pointer; font-size: .84rem; color: inherit;
  border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-card, var(--color-neutral-primary));
}
.ref-btn--primary { border-color: transparent; background: var(--hub-accent, var(--color-brand)); color: #fff; }
.ref-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; align-items: start; }
.ref-title { display: flex; align-items: center; gap: 8px; margin: 0 0 10px; font-size: 1rem; font-weight: 600; }
.ref-count { padding: 1px 8px; border-radius: 999px; font-size: .78rem; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, var(--color-brand)); }
.ref-list { display: grid; gap: 4px; margin: 0; padding: 0; list-style: none; }
.ref-person { display: grid; gap: 1px; margin: 0; padding: 8px 0; }
.ref-list .ref-person + .ref-person { border-top: 1px solid var(--hub-line, var(--color-border-default)); }
.ref-person span { color: var(--hub-muted, var(--color-body-subtle)); font-size: .84rem; }
.ref-warn { margin: 0; font-size: .9rem; color: #b45309; background: rgba(245, 158, 11, .1); border-color: rgba(245, 158, 11, .35); }
.ref-muted { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; }
.ref-wide { grid-column: 1 / -1; }
.ref-tiers { width: 100%; margin-top: 10px; border-collapse: collapse; font-size: .88rem; }
.ref-tiers th { padding: 8px 10px; text-align: left; font-size: .76rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
.ref-tiers td { padding: 9px 10px; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); vertical-align: top; }
.ref-tiers tr:last-child td { border-bottom: 0; }
.ref-tiers td small { display: block; font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); }
.ref-tiers .num { text-align: right; font-variant-numeric: tabular-nums; }
.ref-warn--inline { margin: 10px 0 0; padding: 8px 12px; border-radius: 10px; border: 1px solid rgba(245, 158, 11, .35); }
.rf-pill { display: inline-flex; align-items: center; flex-shrink: 0; max-width: 46%; padding: 3px 9px; border-radius: 999px; font-size: 11.5px; font-weight: 700; line-height: 1.3; text-align: right; color: var(--hub-muted, #6b6880); background: color-mix(in srgb, currentColor 10%, transparent); }
.rf-pill--ok { color: #15803d; background: rgba(22, 163, 74, .13); }
.rf-pill--warn { color: #b45309; background: rgba(245, 158, 11, .16); }
.rf-pill--info { color: #1d4ed8; background: rgba(37, 99, 235, .12); }
.rf-pill--bad { color: #b91c1c; background: rgba(220, 38, 38, .12); }
html[data-mode="dark"] .rf-pill--ok { color: #4ade80; }
html[data-mode="dark"] .rf-pill--warn { color: #fbbf24; }
html[data-mode="dark"] .rf-pill--info { color: #93c5fd; }
html[data-mode="dark"] .rf-pill--bad { color: #f87171; }
.rf-reward { gap: 10px; }
.ref-people .rf-pill { max-width: none; }
.ref-camp { margin-top: 12px; text-decoration: none; }
.ref-order, .rf-order { color: var(--hub-accent, #6d4aff); font-weight: 600; text-decoration: none; overflow-wrap: anywhere; }
.ref-order:hover, .rf-order:hover { text-decoration: underline; }
.rf-order { display: block; font-size: 12px; }
.rf-camp { align-self: flex-start; display: inline-flex; align-items: center; gap: 6px; color: var(--mx-violet, #6a4bff); font-size: 13.5px; font-weight: 800; text-decoration: none; }
@media (max-width: 900px) { .ref-hero, .ref-grid { grid-template-columns: minmax(0, 1fr); } }
</style>
