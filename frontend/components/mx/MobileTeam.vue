<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { startOfMonth } from "date-fns"
import { Search, SlidersHorizontal, Star, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { formatMinor } from "~/lib/format/money"
import { coverColors, personInitials as initials, toneVar, type Tone } from "~/lib/mx"

// Đội nhóm on a phone, "VIP Aurora" (owner, 2026-10-24, canvas H_Team): the month's orders and commission, then every
// member with their month. Before: approved concept H7, 2026-10-09: the branch's commission this month, the top three, and
// every member with their month and identity status. Only the people this person may see (server scope); the
// month's commission is the approved orders of the month, by order date.
type Member = Record<string, unknown> & { id: string; name: string }
type Order = { status: string; created_at: string; publisher_id?: string; publisher_commission?: number }
const tenant = useTenantStore()
const members = useQuery({ queryKey: ["/api/v1/publishers"], queryFn: () => api<{ data: Member[] }>("/api/v1/publishers") })
const orders = useQuery({ queryKey: ["/api/v1/conversions"], queryFn: () => api<{ data: Order[] }>("/api/v1/conversions") })
const month = startOfMonth(new Date())
const stats = computed(() => {
  const m = new Map<string, { money: number; n: number }>()
  for (const o of orders.data.value?.data ?? []) {
    if (!o.publisher_id || new Date(o.created_at) < month) continue
    const cur = m.get(o.publisher_id) ?? { money: 0, n: 0 }
    cur.n++
    if (o.status === "approved" || o.status === "paid") cur.money += Number(o.publisher_commission) || 0
    m.set(o.publisher_id, cur)
  }
  return m
})
const q = ref("")
const all = computed(() => (members.data.value?.data ?? []).filter((m) => m.status !== "disabled").map((m) => ({ ...m, money: stats.value.get(m.id)?.money ?? 0, n: stats.value.get(m.id)?.n ?? 0 }) as Member & { money: number; n: number }))
const total = computed(() => all.value.reduce((s, m) => s + m.money, 0))
const orderCount = computed(() => all.value.reduce((s, m) => s + m.n, 0))
const noKyc = computed(() => all.value.filter((m) => !["approved", "exempt"].includes(String(m.kyc_status || ""))).length)
const top = computed(() => [...all.value].filter((m) => m.money > 0).sort((a, b) => b.money - a.money).slice(0, 3))
const podium = computed(() => (top.value.length === 3 ? [top.value[1]!, top.value[0]!, top.value[2]!] : top.value))
// Filters (owner, 2026-10-24: "Đội nhóm hạn chế quá nhiều bộ lọc"): quick chips, then role / TeamLead / AM / region
// and the order of the list in a sheet.
const quick = ref<"" | "orders" | "idle" | "nokyc" | "kycwait">("")
const quicks = [["", "Tất cả"], ["orders", "Có đơn tháng này"], ["idle", "Chưa có đơn"], ["nokyc", "Chưa định danh"], ["kycwait", "Chờ duyệt định danh"]] as const
const roleF = ref("")
const tlF = ref("")
const amF = ref("")
const regionF = ref("")
const sortBy = ref<"money" | "orders" | "name" | "new">("money")
const sheet = ref(false)
const values = (k: string) => [...new Set(all.value.map((m) => String(m[k] ?? "").trim()).filter(Boolean))].sort((a, b) => a.localeCompare(b, "vi"))
const roles = computed(() => values("role"))
const tls = computed(() => values("team_lead_name"))
const ams = computed(() => values("am_name"))
const regions = computed(() => values("region"))
const more = computed(() => [roleF.value, tlF.value, amF.value, regionF.value].filter(Boolean).length + (sortBy.value !== "money" ? 1 : 0))
function clearMore() { roleF.value = ""; tlF.value = ""; amF.value = ""; regionF.value = ""; sortBy.value = "money" }
const list = computed(() => {
  const needle = q.value.trim().toLocaleLowerCase("vi")
  const kycOk = (m: Member) => ["approved", "exempt"].includes(String(m.kyc_status || ""))
  const rows = all.value.filter((m) => (!needle || [m.name, m.rd_code, m.email, m.phone, m.team_lead_name, m.am_name].some((v) => String(v ?? "").toLocaleLowerCase("vi").includes(needle)))
    && (quick.value !== "orders" || m.n > 0) && (quick.value !== "idle" || m.n === 0)
    && (quick.value !== "nokyc" || !kycOk(m)) && (quick.value !== "kycwait" || m.kyc_status === "pending")
    && (!roleF.value || m.role === roleF.value) && (!tlF.value || m.team_lead_name === tlF.value)
    && (!amF.value || m.am_name === amF.value) && (!regionF.value || m.region === regionF.value))
  const byName = (a: Member, b: Member) => String(a.name).localeCompare(String(b.name), "vi")
  if (sortBy.value === "name") return rows.sort(byName)
  if (sortBy.value === "orders") return rows.sort((a, b) => b.n - a.n || byName(a, b))
  if (sortBy.value === "new") return rows.sort((a, b) => String(b.created_at ?? "").localeCompare(String(a.created_at ?? "")))
  return rows.sort((a, b) => b.money - a.money || byName(a, b))
})
const kyc: Record<string, [string, Tone]> = { approved: ["Đã định danh", "green"], exempt: ["Miễn định danh", "green"], pending: ["Chờ duyệt", "orange"], rejected: ["Bị trả lại", "red"], none: ["Chưa định danh", "red"] }
const kycOf = (m: Member) => kyc[String(m.kyc_status || "none")] ?? kyc.none!
const short = (n: number) => (n >= 1_000_000 ? `${(n / 1_000_000).toLocaleString("vi-VN", { maximumFractionDigits: 1 })} tr` : formatMinor(n))
const medal = ["#9AA3B2", "#E8A800", "#C2410C"]
const pager = usePager(list, 15)
watch([q, quick, roleF, tlF, amF, regionF, sortBy], () => pager.reset())
const role = computed(() => tenant.context?.role_name || "")
</script>

<template>
  <div class="au tm2">
    <div class="au-glow" style="height: 300px" />
    <AuHead :title="'Đội nhóm'" :sub="`${all.length} thành viên${role ? ` · ${role}` : ''}`">
      <InviteButton round />
    </AuHead>
    <div class="au-body">
      <div class="tm2__stats">
        <div class="au-glass"><span class="au-muted">Đơn tháng {{ month.getMonth() + 1 }}</span><b class="au-num">{{ orderCount.toLocaleString("vi-VN") }}</b></div>
        <div class="au-glass"><span class="au-muted">Hoa hồng đã duyệt</span><b class="au-num au-plus">{{ short(total) }}</b></div>
      </div>
    </div>
    <div class="au-bar">
      <div class="au-tools">
        <label class="au-search"><Search :size="18" /><input v-model="q" type="text" inputmode="search" enterkeyhint="search" autocomplete="off" autocorrect="off" spellcheck="false" placeholder="Tên, mã RD, SĐT, TL, AM" aria-label="Tìm thành viên" /></label>
        <button type="button" class="au-round tm2__filter" :aria-pressed="more > 0" aria-label="Bộ lọc" @click="sheet = true"><SlidersHorizontal :size="20" /><span v-if="more" class="au-count">{{ more }}</span></button>
      </div>
      <div class="au-chips" role="group" aria-label="Lọc nhanh">
        <button v-for="[k, l] in quicks" :key="k" type="button" class="au-chip" :aria-pressed="quick === k" @click="quick = k">{{ l }}</button>
      </div>
    </div>
    <div class="au-body">
      <span class="au-muted tm2__count">{{ list.length.toLocaleString("vi-VN") }} / {{ all.length.toLocaleString("vi-VN") }} thành viên</span>
      <div v-if="list.length" class="au-list">
        <NuxtLink v-for="(m, i) in pager.rows" :key="m.id" :to="`/user_manager/members/${m.id}`" class="au-row au-in" :style="{ animationDelay: `${Math.min(i, 10) * 25}ms` }">
          <span class="au-ini au-ini--round tm2__av">{{ initials(m.name) }}</span>
          <span class="au-row__main"><b>{{ m.name }}</b><small>{{ [m.rd_code, m.role, kycOf(m)[0]].filter(Boolean).join(" · ") }}</small><small v-if="m.team_lead_name || m.am_name">{{ [m.team_lead_name ? `TL ${m.team_lead_name}` : "", m.am_name ? `AM ${m.am_name}` : ""].filter(Boolean).join(" · ") }}</small></span>
          <span class="au-row__end"><b class="au-num tm2__n">{{ m.n }} đơn</b><small class="au-num au-plus tm2__m">{{ short(m.money) }}</small></span>
        </NuxtLink>
      </div>
      <p v-else-if="members.data.value" class="au-empty">{{ q || quick || more ? "Không có ai khớp bộ lọc." : "Chưa có thành viên." }}</p>
      <AuPager :pager="pager" />
      <p v-if="noKyc" class="au-muted tm2__note">{{ noKyc }} thành viên chưa định danh.</p>
    </div>
    <Teleport to="body">
      <div v-if="sheet" class="au-sheet" role="dialog" aria-modal="true" aria-label="Bộ lọc" @click.self="sheet = false">
        <div class="au-sheet__panel">
          <span class="au-sheet__grip" />
          <div class="au-sheet__head"><h2>Bộ lọc</h2><button type="button" class="au-sheet__x" aria-label="Đóng" @click="sheet = false"><X :size="20" /></button></div>
          <label v-if="roles.length" class="au-field"><span>Vai trò</span><select v-model="roleF"><option value="">Tất cả</option><option v-for="v in roles" :key="v" :value="v">{{ v }}</option></select></label>
          <label v-if="tls.length" class="au-field"><span>TeamLead</span><select v-model="tlF"><option value="">Tất cả</option><option v-for="v in tls" :key="v" :value="v">{{ v }}</option></select></label>
          <label v-if="ams.length" class="au-field"><span>AM</span><select v-model="amF"><option value="">Tất cả</option><option v-for="v in ams" :key="v" :value="v">{{ v }}</option></select></label>
          <label v-if="regions.length" class="au-field"><span>Vùng</span><select v-model="regionF"><option value="">Tất cả</option><option v-for="v in regions" :key="v" :value="v">{{ v }}</option></select></label>
          <label class="au-field"><span>Sắp xếp</span><select v-model="sortBy"><option value="money">Hoa hồng tháng này</option><option value="orders">Số đơn tháng này</option><option value="name">Tên A–Z</option><option value="new">Mới tham gia</option></select></label>
          <div class="au-dock__two"><button type="button" class="au-btn au-btn--glass" @click="clearMore">Bỏ lọc</button><button type="button" class="au-btn" @click="sheet = false">Xem {{ list.length }} người</button></div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.tm2__stats { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.tm2__stats > div { display: grid; gap: 2px; padding: 12px 14px; border-radius: 18px; min-width: 0; }
.tm2__stats span { font-size: 12px; }
.tm2__stats b { font-size: 22px; font-weight: 600; }
.tm2__av { width: 44px; height: 44px; font-size: 15px; font-weight: 600; }
.tm2__n { font-size: 13px; font-weight: 600; }
.tm2__m { font-size: 12px; font-weight: 500; }
.tm2__note { margin: 0 2px; font-size: 12.5px; }
.tm2__count { font-size: 12px; }
.tm2__filter { border-radius: 16px; height: 46px; width: 46px; }
.tm2__filter[aria-pressed="true"] { background: #fff; color: #07060f; }
</style>
