<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowLeft, ChevronRight, Search, Trash2, Undo2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { payoutLabel } from "~/lib/affiliate/present"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { toast } from "~/stores/toast"
import { coverColors, personInitials } from "~/lib/mx"

// Khoán hoa hồng by person (owner, 2026-10-07): pick a member, see every campaign — and every level of a campaign
// that pays by level (TinVay High / Medium / Low) — with their price there, type what you want and press one Lưu.
// Under an AM / TeamLead with a rate a line is that manager's split for the person (the admin sets it for them).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type Rate = { kind: "fixed" | "percent"; amount: number; first?: number | null }
type Member = { id: string; name: string; email: string; code: string; role: string; manager: string; priced: number }
type Level = { level: string; default: Rate | null; price: Rate | null; split: Rate | null; manager_rate: Rate | null; effective: Rate | null; source: "" | "price" | "manager" }
type Camp = { id: string; code: string; name: string; status: string; commission: unknown; levels: Level[]; first_bps?: number }
type View = { campaigns: Camp[]; problems: string[] }

const client = useQueryClient()
const route = useRoute()
const roleName: Record<string, string> = { hod: "HOD", am: "AM", team_lead: "TeamLead", publisher: "Publisher", dsa: "DSA", tsa: "TSA", sale_admin: "Sale Admin" }

const members = useQuery({ queryKey: ["/api/v1/pricing/members"], queryFn: () => api<{ data: Member[] }>("/api/v1/pricing/members") })
const q = ref("")
const roleFilter = ref("")
const list = computed(() => {
  const term = q.value.trim().toLowerCase()
  return (members.data.value?.data ?? []).filter((m) => (!roleFilter.value || m.role === roleFilter.value) && (!term || `${m.name} ${m.code} ${m.email} ${m.manager}`.toLowerCase().includes(term)))
})
// Paged (owner, 2026-10-24: "Khoán không có phân trang?").
const peoplePager = usePager(list, 20)
watch([q, roleFilter], () => peoplePager.reset())
const roleCounts = computed(() => {
  const out: Record<string, number> = {}
  for (const m of members.data.value?.data ?? []) out[m.role] = (out[m.role] ?? 0) + 1
  return out
})
const picked = ref(typeof route.query.member === "string" ? route.query.member : "")
const person = computed(() => members.data.value?.data.find((m) => m.id === picked.value))

const key = computed(() => [`/api/v1/pricing/members/${picked.value}`])
const view = useQuery({
  queryKey: key,
  enabled: computed(() => Boolean(picked.value)),
  queryFn: () => api<{ data: View }>(`/api/v1/pricing/members/${picked.value}`),
})
const camps = computed(() => view.data.value?.data.campaigns ?? [])

const pct = new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 2 })
// Ticked people (Khoán hàng loạt, below); declared first because reset() reads it.
const ticked = ref<Set<string>>(new Set())
const bulkMode = computed(() => ticked.value.size > 0)
const show = (r: Rate) => (r.kind === "percent" ? `${pct.format(r.amount / 100)} %` : formatMinor(r.amount))
const splitting = (l: Level) => l.source === "manager" && Boolean(l.manager_rate)
const saved = (l: Level) => (splitting(l) ? l.split : l.price)
function why(l: Level) {
  if (l.source === "manager") return l.split ? `Do ${person.value?.manager || "quản lý"} chia` : `Chờ ${person.value?.manager || "quản lý"} chia — đang 0`
  if (l.source === "price") return "Giá khoán"
  return "Giá chung"
}
const general = (c: Camp, l: Level) => (l.default ? show(l.default) : payoutLabel(c.commission, "publisher"))

// What is typed, per campaign level; compared with what is saved to know what changed.
type Draft = { kind: Rate["kind"]; amount: number | null; first: number | null; remove: boolean }
const drafts = reactive<Record<string, Draft>>({})
const k = (c: Camp, l: Level) => `${c.id}|${l.level}`
function reset() {
  for (const key of Object.keys(drafts)) delete drafts[key]
  for (const c of camps.value) {
    for (const l of c.levels) {
      const r = saved(l)
      drafts[k(c, l)] = { kind: splitting(l) ? l.manager_rate!.kind : (r?.kind ?? l.default?.kind ?? "fixed"), amount: bulkMode.value ? null : (r?.amount ?? null), first: bulkMode.value ? null : (r?.first ?? null), remove: false }
    }
  }
}
watch(camps, reset, { immediate: true })

const changes = computed(() => {
  const out: { campaign: string; level: string; split: boolean; remove: boolean; kind: string; amount: number; first: number | null }[] = []
  for (const c of camps.value) {
    for (const l of c.levels) {
      const d = drafts[k(c, l)]
      if (!d) continue
      // Khoán hàng loạt: only what is typed, always as the admin's own price.
      if (bulkMode.value) {
        if (!d.remove && d.amount !== null) out.push({ campaign: c.id, level: l.level, split: false, remove: false, kind: d.kind, amount: d.amount, first: twoParts(c) ? d.first : null })
        continue
      }
      const r = saved(l)
      const split = splitting(l)
      const first = twoParts(c) ? d.first : null
      if ((d.remove || d.amount === null) && r) out.push({ campaign: c.id, level: l.level, split, remove: true, kind: r.kind, amount: 0, first: null })
      else if (!d.remove && d.amount !== null && (!r || r.amount !== d.amount || r.kind !== d.kind || (r.first ?? null) !== first)) out.push({ campaign: c.id, level: l.level, split, remove: false, kind: d.kind, amount: d.amount, first })
    }
  }
  return out
})
const dirty = (c: Camp, l: Level) => changes.value.some((x) => x.campaign === c.id && x.level === l.level)

const saving = ref(false)
async function save() {
  if (!changes.value.length) return
  const bad = firstProblem()
  if (bad) return void toast({ tone: "error", title: bad })
  if (bulkMode.value) return saveBulk()
  saving.value = true
  try {
    const res = await api<{ data: View }>(`/api/v1/pricing/members/${picked.value}`, { method: "PUT", body: { changes: changes.value } })
    client.setQueryData(key.value, res)
    void members.refetch()
    if (res.data.problems.length) toast({ tone: "error", title: "Chưa lưu được: " + res.data.problems.join("; ") })
    else toast({ tone: "success", title: "Đã lưu giá khoán" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
async function pick(id: string) {
  if (id !== picked.value && changes.value.length && !(await askConfirm({ kind: "warning", title: `Còn ${changes.value.length} thay đổi chưa lưu. Bỏ qua và chuyển người?`, ok: "Bỏ qua" }))) return
  picked.value = id
}

// Khoán hàng loạt (owner, 2026-10-31: "có khoán hàng loạt được"): tick several people, type the prices once, Lưu.
const tickedPeople = computed(() => (members.data.value?.data ?? []).filter((m) => ticked.value.has(m.id)))
function tick(id: string) {
  const s2 = new Set(ticked.value)
  if (s2.has(id)) s2.delete(id)
  else s2.add(id)
  ticked.value = s2
}
const pageTicked = computed(() => peoplePager.rows.length > 0 && peoplePager.rows.every((m) => ticked.value.has(m.id)))
function tickPage() {
  const s2 = new Set(ticked.value)
  for (const m of peoplePager.rows) pageTicked.value ? s2.delete(m.id) : s2.add(m.id)
  ticked.value = s2
}
// The table needs a campaign list; in bulk mode it is read through the first ticked person (their prices unused).
watch(bulkMode, (on) => { if (on && !picked.value) picked.value = [...ticked.value][0] ?? "" ; reset() })
async function saveBulk() {
  saving.value = true
  try {
    const res = await api<{ data: { members: number; problems: string[] } }>("/api/v1/pricing/bulk", { method: "PUT", body: { members: [...ticked.value], changes: changes.value } })
    await Promise.all([members.refetch(), client.invalidateQueries({ queryKey: ["/api/v1/pricing/members"] })])
    if (res.data.problems.length) toast({ tone: "error", title: `Đã khoán cho ${res.data.members} người, còn ${res.data.problems.length} chỗ chưa lưu: ` + res.data.problems.slice(0, 3).join("; ") })
    else toast({ tone: "success", title: `Đã khoán ${changes.value.length} mức cho ${res.data.members} người` })
    ticked.value = new Set()
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không khoán được") })
  } finally {
    saving.value = false
  }
}

// Hai kỳ chi (owner, 2026-10-31: "set quyết định chi bao nhiêu % và nhận bao nhiêu % cho 2 kỳ chi"): on a campaign
// whose project pays weekly + T+1 (Lịch chi in Đối soát), kỳ 1 is typed, kỳ 2 is the rest.
const twoParts = (c: Camp) => (c.first_bps ?? 0) > 0
const capOf = (c: Camp) => pct.format((c.first_bps ?? 0) / 100)
function restOf(d?: Draft) {
  if (!d || d.amount === null) return "—"
  const first = d.first ?? null
  if (first === null) return "Theo lịch"
  const rest = d.amount - first
  return rest < 0 ? "?" : show({ kind: d.kind, amount: rest })
}
function firstProblem() {
  for (const c of camps.value) for (const l of c.levels) {
    const d = drafts[k(c, l)]
    if (d && twoParts(c) && d.first !== null && d.amount !== null && d.first > d.amount) return `${c.name}${l.level ? " · " + l.level : ""}: kỳ 1 lớn hơn tổng mức`
  }
  return ""
}
const nowText = (r: Rate | null | undefined, c: Camp) => (!r ? "" : twoParts(c) && r.first !== undefined && r.first !== null ? `${show(r)} (${show({ kind: r.kind, amount: r.first })} + ${show({ kind: r.kind, amount: r.amount - r.first })})` : show(r))

// Fill one price into the ticked campaigns (every level), then Lưu as usual.
const chosen = ref<Set<string>>(new Set())
watch(picked, () => { chosen.value = new Set() })
const allChosen = computed(() => camps.value.length > 0 && camps.value.every((c) => chosen.value.has(c.id)))
function toggle(id: string) {
  const s = new Set(chosen.value)
  if (s.has(id)) s.delete(id)
  else s.add(id)
  chosen.value = s
}
function toggleAll() {
  chosen.value = allChosen.value ? new Set() : new Set(camps.value.map((c) => c.id))
}
const bulk = reactive<{ kind: Rate["kind"]; amount: number | null; first: number | null }>({ kind: "percent", amount: null, first: null })
function fill() {
  if (bulk.amount === null) return void toast({ tone: "error", title: "Nhập giá để điền" })
  let n = 0
  for (const c of camps.value) {
    if (!chosen.value.has(c.id)) continue
    for (const l of c.levels) {
      if (splitting(l) && l.manager_rate!.kind !== bulk.kind) continue
      drafts[k(c, l)] = { kind: bulk.kind, amount: bulk.amount, first: twoParts(c) ? bulk.first : null, remove: false }
      n++
    }
  }
  toast({ tone: "success", title: `Đã điền ${n} dòng — bấm Lưu để ghi` })
}
// Phone (owner, 2026-10-12: no squeezed desktop): people list → one person's campaigns, each level a card row.
const phone = usePhone()
</script>
<template>
  <div v-if="phone && !picked" class="mx-page">
    <MxHero title="Khoán hoa hồng" sub="Chọn một người để khoán giá ở các chiến dịch." fallback="/menu" />
    <div class="au-bar mx-stick">
      <div class="au-tools"><label class="au-search"><Search :size="18" /><input v-model="q" type="text" inputmode="search" enterkeyhint="search" autocomplete="off" autocorrect="off" spellcheck="false" placeholder="Tìm tên, mã RD, quản lý" aria-label="Tìm người" /></label></div>
      <div class="au-chips">
        <button type="button" class="au-chip" :aria-pressed="!roleFilter" @click="roleFilter = ''">Tất cả</button>
        <button v-for="(n, r) in roleCounts" :key="r" type="button" class="au-chip" :aria-pressed="roleFilter === r" @click="roleFilter = String(r)">{{ roleName[r] || r }} <b>{{ n }}</b></button>
      </div>
    </div>
    <div class="mx-body">
      <section class="mx-card">
        <button v-for="m in peoplePager.rows" :key="m.id" type="button" class="mx-row" @click="pick(m.id)">
          <span class="kpp-av" :style="{ background: coverColors(m.name || m.email)[0] }">{{ personInitials(m.name || m.email) }}</span>
          <span class="mx-row__main"><b>{{ m.name || m.email }}</b><small>{{ [m.code, roleName[m.role] || m.role].filter(Boolean).join(" · ") }}</small></span>
          <span v-if="m.priced" class="mx-pill" :style="{ color: 'var(--mx-violet)', background: 'var(--mx-violet-t)' }">{{ m.priced }} CD</span>
          <ChevronRight :size="18" class="kpp-go" />
        </button>
        <p v-if="members.data.value && !list.length" class="kpp-none">Không có ai khớp.</p>
      </section>
      <AuPager :pager="peoplePager" />
    </div>
  </div>
  <div v-else-if="phone" class="mx-page mx-page--bar">
    <MxHero :title="person?.name || 'Khoán hoa hồng'" :sub="[person?.code, roleName[person?.role || ''] || person?.role, person?.manager ? `Quản lý: ${person?.manager}` : ''].filter(Boolean).join(' · ')" :back="false">
      <template #right><button type="button" class="mx-hero__btn" @click="pick('')"><ArrowLeft :size="16" /> Danh sách</button></template>
    </MxHero>
    <div class="mx-body">
      <section class="mx-card kpp-bulk">
        <div class="mx-sect"><h2>Điền nhanh</h2><label class="kpp-check"><input type="checkbox" :checked="allChosen" @change="toggleAll" /> Chọn tất cả</label></div>
        <div class="kpp-edit">
          <span class="kpp-seg" role="group" aria-label="Đơn vị"><button type="button" :aria-pressed="bulk.kind === 'fixed'" @click="bulk.kind = 'fixed'">đ</button><button type="button" :aria-pressed="bulk.kind === 'percent'" @click="bulk.kind = 'percent'">%</button></span>
          <RateInput v-model="bulk.amount" :kind="bulk.kind" :placeholder="bulk.kind === 'percent' ? '3,5' : '80.000'" />
        </div>
        <button type="button" class="mx-btn mx-btn--soft mx-btn--sm" :disabled="!chosen.size" @click="fill">Điền cho {{ chosen.size }} chiến dịch đã chọn</button>
      </section>
      <p v-if="view.isError.value" class="mx-alert mx-alert--bad">Không tải được: {{ errorMessage(view.error.value, "") }}</p>
      <section v-for="c in camps" :key="c.id" class="mx-card kpp-camp" :class="{ 'kpp-paused': c.status !== 'active' }">
        <label class="kpp-camp__head">
          <input type="checkbox" :checked="chosen.has(c.id)" @change="toggle(c.id)" />
          <span class="mx-row__main"><b>{{ c.name }}</b><small>{{ c.code }}<template v-if="c.status !== 'active'"> · Tạm dừng</template></small></span>
        </label>
        <div v-for="l in c.levels" :key="l.level" class="kpp-line" :class="{ 'kpp-line--set': saved(l), 'kpp-line--dirty': dirty(c, l), 'kpp-line--gone': drafts[k(c, l)]?.remove }">
          <div class="kpp-line__top">
            <b>{{ l.level || "Mọi đơn" }}</b>
            <span>Giá chung {{ general(c, l) }}</span>
          </div>
          <div class="kpp-line__now"><b :class="{ 'kpp-zero': l.effective && l.effective.amount === 0 }">{{ l.effective ? show(l.effective) : general(c, l) }}</b><small>{{ why(l) }}</small></div>
          <small v-if="splitting(l)" class="kpp-mode">Chia thay {{ person?.manager }} · tối đa {{ show(l.manager_rate!) }}</small>
          <div class="kpp-edit">
            <span v-if="!splitting(l)" class="kpp-seg" role="group" aria-label="Đơn vị"><button type="button" :aria-pressed="drafts[k(c, l)]?.kind === 'fixed'" @click="drafts[k(c, l)]!.kind = 'fixed'">đ</button><button type="button" :aria-pressed="drafts[k(c, l)]?.kind === 'percent'" @click="drafts[k(c, l)]!.kind = 'percent'">%</button></span>
            <RateInput v-if="drafts[k(c, l)]" v-model="drafts[k(c, l)]!.amount" :kind="drafts[k(c, l)]!.kind" :placeholder="splitting(l) ? 'Mức chia' : 'Giá khoán'" />
            <button v-if="saved(l) && !drafts[k(c, l)]?.remove" type="button" class="kpp-del" :aria-label="splitting(l) ? 'Bỏ mức chia' : 'Bỏ giá khoán'" @click="drafts[k(c, l)]!.remove = true"><Trash2 :size="17" /></button>
            <button v-else-if="drafts[k(c, l)]?.remove" type="button" class="kpp-del" aria-label="Giữ lại" @click="drafts[k(c, l)]!.remove = false"><Undo2 :size="17" /></button>
          </div>
        </div>
      </section>
    </div>
    <div class="mx-actionbar">
      <button type="button" class="mx-btn mx-btn--ghost" :disabled="!changes.length || saving" @click="reset">Bỏ thay đổi</button>
      <button type="button" class="mx-btn" :disabled="!changes.length || saving" @click="save">{{ changes.length ? `Lưu ${changes.length} thay đổi` : "Lưu" }}</button>
    </div>
  </div>
  <div v-else class="kh">
    <header class="kh-top">
      <div>
        <p class="kh-eyebrow">Tài chính</p>
        <h1>Khoán hoa hồng</h1>
        <p class="kh-sub">Bấm một người để khoán giá từng chiến dịch, hoặc tick nhiều người để khoán hàng loạt. Chiến dịch chi 2 kỳ thì nhập luôn phần kỳ 1 (tuần); kỳ 2 (T+1) là phần còn lại.</p>
      </div>
      <div class="kh-legend"><span><i class="src-price" />Giá khoán</span><span><i class="src-manager" />Quản lý chia</span><span><i class="src-general" />Giá chung</span></div>
    </header>

    <div class="kh-grid">
      <aside class="kh-people">
        <label class="kh-search"><Search :size="16" /><input v-model="q" placeholder="Tìm tên, mã RD, quản lý" /></label>
        <div class="kh-tabs">
          <button type="button" :class="{ on: !roleFilter }" @click="roleFilter = ''">Tất cả <b>{{ members.data.value?.data.length ?? 0 }}</b></button>
          <button v-for="(n, r) in roleCounts" :key="r" type="button" :class="{ on: roleFilter === r }" @click="roleFilter = String(r)">{{ roleName[r] || r }} <b>{{ n }}</b></button>
        </div>
        <label class="kh-tickall"><input type="checkbox" :checked="pageTicked" @change="tickPage" /> Chọn cả trang để khoán hàng loạt</label>
        <LoadingState v-if="members.isPending.value" />
        <ul v-else class="kh-list">
          <li v-for="m in peoplePager.rows" :key="m.id" :class="{ on: !bulkMode && picked === m.id, ticked: ticked.has(m.id) }">
            <input type="checkbox" :checked="ticked.has(m.id)" :aria-label="`Chọn ${m.name}`" @change="tick(m.id)" />
            <button type="button" @click="ticked.size ? tick(m.id) : pick(m.id)">
              <span class="kh-av" :style="{ background: coverColors(m.name || m.email)[0] }">{{ personInitials(m.name || m.email) }}</span>
              <span class="kh-who"><b>{{ m.name || m.email }}</b><small>{{ [m.code, roleName[m.role] || m.role].filter(Boolean).join(" · ") }}<template v-if="m.manager"> · dưới {{ m.manager }}</template></small></span>
              <span v-if="m.priced" class="kh-count" :title="`${m.priced} chiến dịch đã khoán / chia`">{{ m.priced }}</span>
            </button>
          </li>
          <li v-if="!list.length" class="kh-none">Không có ai khớp.</li>
        </ul>
        <ListPager :pager="peoplePager" />
      </aside>

      <section class="kh-main">
        <EmptyState v-if="!picked && !bulkMode" title="Chọn người để khoán" body="Bấm một người ở bên trái, hoặc tick nhiều người để khoán cùng một giá." />
        <template v-else>
          <header class="kh-person">
            <template v-if="bulkMode">
              <div class="kh-person__id"><span class="kh-av kh-av--many">{{ ticked.size }}</span><div><h2>Khoán hàng loạt cho {{ ticked.size }} người</h2><small>{{ tickedPeople.slice(0, 6).map((p) => p.name).join(", ") }}<template v-if="ticked.size > 6"> và {{ ticked.size - 6 }} người khác</template></small></div></div>
              <button type="button" class="kh-btn" @click="ticked = new Set()">Bỏ chọn</button>
            </template>
            <template v-else>
              <div class="kh-person__id"><span class="kh-av" :style="{ background: coverColors(person?.name || '')[0] }">{{ personInitials(person?.name || "") }}</span><div><h2>{{ person?.name }}</h2><small>{{ [person?.code, roleName[person?.role || ""] || person?.role, person?.manager ? `Quản lý: ${person?.manager}` : ""].filter(Boolean).join(" · ") }}</small></div></div>
            </template>
          </header>

          <div class="kh-fill">
            <span class="kh-fill__lbl">Điền nhanh cho các chiến dịch đã tick</span>
            <span class="kh-unit" role="group" aria-label="Đơn vị"><button type="button" :class="{ on: bulk.kind === 'percent' }" @click="bulk.kind = 'percent'">%</button><button type="button" :class="{ on: bulk.kind === 'fixed' }" @click="bulk.kind = 'fixed'">đ</button></span>
            <RateInput v-model="bulk.amount" :kind="bulk.kind" :placeholder="bulk.kind === 'percent' ? 'Tổng, vd 3,7' : '80.000'" />
            <RateInput v-model="bulk.first" :kind="bulk.kind" placeholder="Kỳ 1 (nếu chi 2 kỳ)" />
            <button type="button" class="kh-btn" :disabled="!chosen.size || bulk.amount === null" @click="fill">Điền {{ chosen.size }} chiến dịch</button>
          </div>

          <LoadingState v-if="view.isPending.value" />
          <ErrorState v-else-if="view.isError.value" title="Không tải được" :body="errorMessage(view.error.value, '')" />
          <div v-else class="kh-tablewrap">
            <table class="kh-table">
              <thead>
                <tr><th class="kh-c-check"><input type="checkbox" :checked="allChosen" aria-label="Chọn mọi chiến dịch" @change="toggleAll" /></th><th>Chiến dịch / Mức</th><th>Giá chung</th><th v-if="!bulkMode">Đang nhận</th><th>Giá khoán mới</th><th>Kỳ 1 · tuần</th><th>Kỳ 2 · T+1</th><th /></tr>
              </thead>
              <tbody v-for="c in camps" :key="c.id" :class="{ paused: c.status !== 'active' }">
                <tr class="kh-camp">
                  <td class="kh-c-check"><input type="checkbox" :checked="chosen.has(c.id)" :aria-label="`Chọn ${c.name}`" @change="toggle(c.id)" /></td>
                  <td :colspan="bulkMode ? 6 : 7"><b>{{ c.name }}</b><span class="kh-code">{{ c.code }}</span><span v-if="twoParts(c)" class="kh-tag kh-tag--two">Chi 2 kỳ · tuần tối đa {{ capOf(c) }}%</span><span v-if="c.status !== 'active'" class="kh-tag">Tạm dừng</span></td>
                </tr>
                <tr v-for="l in c.levels" :key="l.level" class="kh-row" :class="{ dirty: dirty(c, l), gone: drafts[k(c, l)]?.remove }">
                  <td />
                  <td class="kh-level">{{ l.level || "Mọi đơn" }}<small v-if="!bulkMode && splitting(l)">{{ person?.manager }} chia · tối đa {{ show(l.manager_rate!) }}</small></td>
                  <td class="kh-muted">{{ general(c, l) }}</td>
                  <td v-if="!bulkMode"><span class="kh-now" :class="`src-${l.source || 'general'}`"><i />{{ l.effective ? nowText(l.effective, c) : general(c, l) }}</span><small class="kh-why">{{ why(l) }}</small></td>
                  <td>
                    <div v-if="drafts[k(c, l)]" class="kh-input">
                      <span v-if="!splitting(l) || bulkMode" class="kh-unit" role="group" aria-label="Đơn vị"><button type="button" :class="{ on: drafts[k(c, l)]!.kind === 'percent' }" @click="drafts[k(c, l)]!.kind = 'percent'">%</button><button type="button" :class="{ on: drafts[k(c, l)]!.kind === 'fixed' }" @click="drafts[k(c, l)]!.kind = 'fixed'">đ</button></span>
                      <RateInput v-model="drafts[k(c, l)]!.amount" :kind="drafts[k(c, l)]!.kind" :placeholder="!bulkMode && splitting(l) ? 'Mức chia' : 'Giá khoán'" />
                    </div>
                  </td>
                  <td><RateInput v-if="twoParts(c) && drafts[k(c, l)]" v-model="drafts[k(c, l)]!.first" :kind="drafts[k(c, l)]!.kind" :placeholder="`≤ ${capOf(c)}`" /><span v-else class="kh-muted">Một kỳ</span></td>
                  <td class="kh-muted">{{ twoParts(c) ? restOf(drafts[k(c, l)]) : "" }}</td>
                  <td class="kh-c-act">
                    <button v-if="!bulkMode && saved(l) && !drafts[k(c, l)]?.remove" type="button" class="kh-icon" :title="splitting(l) ? 'Bỏ mức chia (về 0)' : 'Bỏ giá khoán (về giá chung)'" @click="drafts[k(c, l)]!.remove = true"><Trash2 :size="15" /></button>
                    <button v-else-if="drafts[k(c, l)]?.remove" type="button" class="kh-icon" title="Giữ lại" @click="drafts[k(c, l)]!.remove = false"><Undo2 :size="15" /></button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>

          <footer class="kh-save" :class="{ on: changes.length }">
            <span>{{ changes.length ? (bulkMode ? `${changes.length} mức sẽ khoán cho ${ticked.size} người` : `${changes.length} thay đổi chưa lưu`) : (bulkMode ? "Nhập giá ở các dòng cần khoán" : "Không có thay đổi") }}</span>
            <button type="button" class="kh-btn" :disabled="!changes.length || saving" @click="reset">Bỏ thay đổi</button>
            <button type="button" class="kh-btn kh-btn--primary" :disabled="!changes.length || saving" @click="save">{{ bulkMode ? `Khoán cho ${ticked.size} người` : changes.length ? `Lưu ${changes.length} thay đổi` : "Lưu" }}</button>
          </footer>
        </template>
      </section>
    </div>
  </div>
</template>
<style scoped>
.kh { display: grid; gap: 18px; --kh-line: var(--hub-line, rgba(255,255,255,.08)); --kh-card: var(--hub-card, #14111f); --kh-text: var(--hub-text, #f4f3fa); --kh-muted: var(--hub-muted, #a29db8); --kh-accent: var(--hub-accent, #7c5cff); }
.kh-top { display: flex; align-items: flex-end; justify-content: space-between; gap: 24px; flex-wrap: wrap; }
.kh-eyebrow { margin: 0 0 4px; font-size: 11px; font-weight: 700; letter-spacing: .12em; text-transform: uppercase; color: var(--kh-muted); }
.kh-top h1 { margin: 0; font-size: 28px; font-weight: 800; color: var(--kh-text) !important; }
.kh-sub { margin: 6px 0 0; max-width: 720px; font-size: 13.5px; line-height: 1.55; color: var(--kh-muted); }
.kh-legend { display: flex; gap: 14px; font-size: 12px; color: var(--kh-muted); }
.kh-legend span { display: inline-flex; align-items: center; gap: 6px; }
.kh-legend i, .kh-now i { width: 8px; height: 8px; border-radius: 50%; background: var(--dot); flex: none; }
.src-price { --dot: #22c55e; } .src-manager { --dot: #f59e0b; } .src-general { --dot: #94a3b8; }
.kh-grid { display: grid; grid-template-columns: 330px minmax(0, 1fr); gap: 16px; align-items: start; }
.kh-people, .kh-main { background: var(--kh-card); border: 1px solid var(--kh-line); border-radius: 16px; }
.kh-people { position: sticky; top: 88px; display: grid; gap: 10px; padding: 14px; max-height: calc(100vh - 110px); grid-template-rows: auto auto auto minmax(0, 1fr) auto; }
.kh-search { display: flex; align-items: center; gap: 8px; height: 38px; padding: 0 12px; border: 1px solid var(--kh-line); border-radius: 10px; color: var(--kh-muted); }
.kh-search input { flex: 1; min-width: 0; border: 0; outline: 0; background: transparent; color: var(--kh-text); font: inherit; font-size: 13.5px; }
.kh-tabs { display: flex; flex-wrap: wrap; gap: 6px; }
.kh-tabs button { height: 28px; padding: 0 10px; border: 1px solid var(--kh-line); border-radius: 999px; background: transparent; color: var(--kh-muted); font-size: 12.5px; cursor: pointer; }
.kh-tabs button b { margin-left: 4px; font-weight: 700; color: var(--kh-text); }
.kh-tabs button.on { border-color: transparent; background: var(--kh-accent); color: #fff; }
.kh-tabs button.on b { color: #fff; }
.kh-tickall { display: flex; align-items: center; gap: 8px; font-size: 12.5px; color: var(--kh-muted); }
.kh-list { list-style: none; margin: 0; padding: 0; overflow: auto; display: grid; gap: 2px; align-content: start; }
.kh-list li { display: grid; grid-template-columns: 22px minmax(0, 1fr); align-items: center; gap: 6px; padding-left: 6px; border-radius: 10px; }
.kh-list li:hover { background: color-mix(in srgb, var(--kh-text) 5%, transparent); }
.kh-list li.on { background: color-mix(in srgb, var(--kh-accent) 18%, transparent); }
.kh-list li.ticked { background: color-mix(in srgb, var(--kh-accent) 10%, transparent); }
.kh-list li > button { display: flex; align-items: center; gap: 10px; min-width: 0; padding: 8px 8px 8px 0; border: 0; background: none; color: inherit; text-align: left; cursor: pointer; font: inherit; }
.kh-av { display: grid; place-items: center; width: 34px; height: 34px; flex: none; border-radius: 50%; color: #fff; font-size: 12.5px; font-weight: 800; }
.kh-av--many { background: var(--kh-accent); }
.kh-who { display: grid; min-width: 0; flex: 1; }
.kh-who b { font-size: 13.5px; color: var(--kh-text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.kh-who small { font-size: 11.5px; color: var(--kh-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.kh-count { min-width: 22px; height: 20px; padding: 0 6px; border-radius: 999px; background: color-mix(in srgb, #22c55e 18%, transparent); color: #4ade80; font-size: 11px; font-weight: 700; line-height: 20px; text-align: center; }
.kh-none { padding: 16px 8px; color: var(--kh-muted); font-size: 13px; }
.kh-main { display: grid; min-width: 0; }
.kh-person { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 16px 18px; border-bottom: 1px solid var(--kh-line); }
.kh-person__id { display: flex; align-items: center; gap: 12px; min-width: 0; }
.kh-person__id .kh-av { width: 42px; height: 42px; font-size: 14px; }
.kh-person h2 { margin: 0; font-size: 18px; font-weight: 800; color: var(--kh-text) !important; }
.kh-person small { font-size: 12.5px; color: var(--kh-muted); }
.kh-fill { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; padding: 12px 18px; border-bottom: 1px solid var(--kh-line); background: color-mix(in srgb, var(--kh-text) 3%, transparent); }
.kh-fill__lbl { margin-right: auto; font-size: 12.5px; font-weight: 600; color: var(--kh-muted); }
.kh-fill :deep(input) { width: 140px; }
.kh-unit { display: inline-flex; padding: 2px; border: 1px solid var(--kh-line); border-radius: 8px; flex: none; }
.kh-unit button { width: 28px; height: 28px; border: 0; border-radius: 6px; background: transparent; color: var(--kh-muted); font-weight: 700; cursor: pointer; }
.kh-unit button.on { background: var(--kh-accent); color: #fff; }
.kh-tablewrap { overflow-x: auto; }
.kh-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.kh-table th { position: sticky; top: 0; z-index: 1; padding: 10px 12px; background: var(--kh-card); border-bottom: 1px solid var(--kh-line); color: var(--kh-muted); font-size: 11.5px; font-weight: 700; letter-spacing: .04em; text-transform: uppercase; text-align: left; white-space: nowrap; }
.kh-table td { padding: 8px 10px; border-bottom: 1px solid var(--kh-line); vertical-align: middle; color: var(--kh-text); }
.kh-c-check { width: 36px; text-align: center !important; }
.kh-camp td { padding-top: 14px; background: color-mix(in srgb, var(--kh-text) 2.5%, transparent); }
.kh-camp b { font-size: 14px; font-weight: 800; }
.kh-code { margin-left: 8px; font-size: 11.5px; color: var(--kh-muted); }
.kh-tag { margin-left: 8px; padding: 2px 8px; border-radius: 999px; background: color-mix(in srgb, var(--kh-muted) 18%, transparent); color: var(--kh-muted); font-size: 11px; font-weight: 700; }
.kh-tag--two { background: color-mix(in srgb, #38bdf8 18%, transparent); color: #7dd3fc; }
tbody.paused { opacity: .6; }
.kh-level { font-weight: 700; white-space: nowrap; }
.kh-level small, .kh-why { display: block; font-size: 11.5px; font-weight: 500; color: var(--kh-muted); }
.kh-muted { color: var(--kh-muted) !important; white-space: nowrap; }
.kh-now { display: inline-flex; align-items: center; gap: 6px; font-weight: 700; white-space: nowrap; }
.kh-input { display: flex; align-items: center; gap: 6px; }
.kh-table :deep(input:not([type="checkbox"])) { width: 104px; height: 34px; }
.kh-table input[type="checkbox"], .kh-list input[type="checkbox"], .kh-bulk input[type="checkbox"], .kh-tickall input[type="checkbox"] { width: 16px; height: 16px; accent-color: var(--kh-accent); }
.kh-row.dirty td { background: color-mix(in srgb, var(--kh-accent) 8%, transparent); }
.kh-row.gone td { opacity: .5; text-decoration: line-through; }
.kh-c-act { width: 40px; }
.kh-icon { display: grid; place-items: center; width: 30px; height: 30px; border: 1px solid var(--kh-line); border-radius: 8px; background: transparent; color: var(--kh-muted); cursor: pointer; }
.kh-icon:hover { color: #f87171; border-color: #f87171; }
.kh-save { position: sticky; bottom: 0; display: flex; align-items: center; justify-content: flex-end; gap: 10px; padding: 12px 18px; border-top: 1px solid var(--kh-line); background: var(--kh-card); border-radius: 0 0 16px 16px; }
.kh-save span { margin-right: auto; font-size: 13px; color: var(--kh-muted); }
.kh-save.on span { color: var(--kh-text); font-weight: 700; }
.kh-btn { height: 36px; padding: 0 14px; border: 1px solid var(--kh-line); border-radius: 10px; background: transparent; color: var(--kh-text); font: inherit; font-size: 13.5px; font-weight: 700; cursor: pointer; }
.kh-btn:disabled { opacity: .45; cursor: default; }
.kh-btn--primary { border-color: transparent; background: var(--kh-accent); color: #fff; }
@media (max-width: 1100px) { .kh-grid { grid-template-columns: 1fr; } .kh-people { position: static; max-height: none; } }
.kpp-av { flex-shrink: 0; width: 44px; height: 44px; border-radius: 50%; display: grid; place-items: center; color: #fff; font-size: 14px; font-weight: 800; }
.kpp-go { flex-shrink: 0; color: var(--mx-muted); }
.kpp-none { margin: 0; padding: 16px 0 6px; text-align: center; font-size: 13.5px; color: var(--mx-muted); }
.kpp-bulk, .kpp-camp { gap: 12px; }
.kpp-check { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; font-weight: 700; color: var(--mx-violet); }
.kpp-check input, .kpp-camp__head input { width: 20px; height: 20px; accent-color: var(--mx-violet); flex-shrink: 0; }
.kpp-camp__head { display: flex; align-items: center; gap: 12px; }
.kpp-paused { opacity: .75; }
.kpp-line { display: flex; flex-direction: column; gap: 8px; padding: 12px; border-radius: 18px; background: color-mix(in srgb, var(--mx-muted) 6%, transparent); }
.kpp-line--set { background: var(--mx-violet-t); }
.kpp-line--dirty { background: var(--mx-orange-t); }
.kpp-line--gone .kpp-line__now b { text-decoration: line-through; }
.kpp-line__top { display: flex; justify-content: space-between; gap: 10px; font-size: 13px; }
.kpp-line__top span { color: var(--mx-muted); }
.kpp-line__now { display: flex; align-items: baseline; gap: 8px; flex-wrap: wrap; }
.kpp-line__now b { font-size: 17px; font-weight: 800; }
.kpp-line__now small { font-size: 12px; color: var(--mx-muted); }
.kpp-zero { color: var(--mx-orange); }
.kpp-mode { font-size: 12px; color: var(--mx-violet); }
.kpp-edit { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 8px; align-items: center; }
.kpp-edit :deep(input) { min-height: 48px; font-size: 16px !important; border-radius: 14px !important; }
.kpp-seg { display: inline-flex; padding: 4px; border-radius: 14px; background: var(--mx-card); box-shadow: inset 0 0 0 1.5px var(--mx-line); }
.kpp-seg button { min-width: 40px; height: 40px; border: 0; border-radius: 11px; background: transparent; color: var(--mx-muted); font: inherit; font-size: 15px; font-weight: 800; }
.kpp-seg button[aria-pressed="true"] { background: var(--mx-grad); color: #fff; }
.kpp-del { width: 44px; height: 44px; border: 0; border-radius: 14px; background: var(--mx-red-t); color: var(--mx-red); display: grid; place-items: center; }
/* Phone (concept N03, 2026-10-11): the save bar sits above the bottom navigation; room for it under the list. */
@media (max-width: 767px) {
  .kp--open { padding-bottom: 150px; }
  .kp-save { position: fixed; left: 12px; right: 12px; bottom: calc(env(safe-area-inset-bottom) + 90px); border-radius: 20px; flex-wrap: wrap; }
  .kp-save span { flex-basis: 100%; }
  .kp-save .btn { flex: 1; height: 46px; border-radius: 14px; }
  .kp-camps > li { border-radius: 18px; padding: 12px; }
  .kp-list button { padding: 12px 10px; }
  .kp-edit-row :deep(input) { height: 44px; font-size: 16px; }
}
</style>
