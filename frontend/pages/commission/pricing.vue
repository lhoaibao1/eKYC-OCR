<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowLeft, ChevronRight, Search, Trash2, Undo2, X } from "lucide-vue-next"
import BiSlicer from "~/components/bi/BiSlicer.vue"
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
const onlyPriced = ref(false)
const roleFilter = ref("")
const list = computed(() => {
  const term = q.value.trim().toLowerCase()
  return (members.data.value?.data ?? []).filter((m) => (!onlyPriced.value || m.priced > 0) && (!roleFilter.value || m.role === roleFilter.value) && (!term || `${m.name} ${m.code} ${m.email} ${m.manager}`.toLowerCase().includes(term)))
})
// Paged (owner, 2026-10-24: "Khoán không có phân trang?").
const peoplePager = usePager(list, 20)
watch([q, roleFilter, onlyPriced], () => peoplePager.reset())
const roleSel = computed({ get: () => (roleFilter.value ? [roleFilter.value] : []), set: (v: string[]) => { roleFilter.value = v[0] ?? "" } })
const totals = computed(() => {
  const all = members.data.value?.data ?? []
  return { people: all.length, priced: all.filter((m) => m.priced > 0).length, camps: all.reduce((n, m) => n + m.priced, 0) }
})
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
// Desktop (owner, 2026-11-07: "làm như màn hình powerBI á, bấm vào sẽ hiện popup lên"): ticking people no longer
// switches the page; "Khoán hàng loạt" opens the same popup for them. Phones keep ticking = bulk.
const bulkOpen = ref(false)
const phone = usePhone()
const bulkMode = computed(() => ticked.value.size > 0 && (bulkOpen.value || phone.value))
const show = (r: Rate) => (r.kind === "percent" ? `${pct.format(r.amount / 100)} %` : formatMinor(r.amount))
const splitting = (l: Level) => l.source === "manager" && Boolean(l.manager_rate)
const saved = (l: Level) => (splitting(l) ? l.split : l.price)
function why(l: Level) {
  if (l.source === "manager") return l.split ? `Do ${person.value?.manager || "quản lý"} chia` : `Chờ ${person.value?.manager || "quản lý"} chia — đang 0`
  if (l.source === "price") return "Giá khoán"
  return "Giá chung"
}
const general = (c: Camp, l: Level) => (l.default ? show(l.default) : payoutLabel(c.commission, "publisher"))
// The unit is the campaign's (owner, 2026-11-07: "trên chiến dịch t set giá là % mà trong khoán m lại bắt ngta chọn %
// hay đ?"): a level's own Publisher price on the offer page, else the campaign's Publisher model; a manager's split
// follows the manager's rate. No %/đ switch on this page any more.
function unitOf(c: Camp, l: Level): Rate["kind"] {
  if (splitting(l)) return l.manager_rate!.kind
  if (l.default) return l.default.kind
  return (c.commission as { publisher?: { model?: string } } | null)?.publisher?.model === "fixed" ? "fixed" : "percent"
}

// What is typed, per campaign level; compared with what is saved to know what changed.
type Draft = { kind: Rate["kind"]; amount: number | null; first: number | null; remove: boolean }
const drafts = reactive<Record<string, Draft>>({})
const k = (c: Camp, l: Level) => `${c.id}|${l.level}`
function reset() {
  for (const key of Object.keys(drafts)) delete drafts[key]
  for (const c of camps.value) {
    for (const l of c.levels) {
      const r = saved(l)
      // A price saved earlier in the other unit keeps it (no phantom change); everything new is in the campaign's unit.
      drafts[k(c, l)] = { kind: bulkMode.value ? unitOf(c, l) : splitting(l) ? l.manager_rate!.kind : (r?.kind ?? unitOf(c, l)), amount: bulkMode.value ? null : (r?.amount ?? null), first: bulkMode.value ? null : (r?.first ?? null), remove: false }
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
watch(bulkMode, (on) => { if (on && (bulkOpen.value || !picked.value)) picked.value = [...ticked.value][0] ?? "" ; reset() })
function openBulk() {
  if (!ticked.value.size) return
  bulkOpen.value = true
}
// Closing the popup with unsaved prices asks first (in-app confirm, never window.confirm).
async function closeDlg() {
  if (saving.value) return
  if (changes.value.length && !(await askConfirm({ kind: "warning", title: `Còn ${changes.value.length} thay đổi chưa lưu. Đóng và bỏ qua?`, ok: "Bỏ qua" }))) return
  bulkOpen.value = false
  picked.value = ""
}
async function saveBulk() {
  // Khoán hàng loạt replaces the old prices at these levels: say so before writing (owner, 2026-11-07).
  if (!(await askConfirm({ kind: "warning", title: `Khoán ${changes.value.length} mức cho ${ticked.value.size} người?`, body: "Giá khoán cũ của họ ở các mức này sẽ được thay.", ok: "Khoán" }))) return
  saving.value = true
  try {
    const res = await api<{ data: { members: number; problems: string[] } }>("/api/v1/pricing/bulk", { method: "PUT", body: { members: [...ticked.value], changes: changes.value } })
    await Promise.all([members.refetch(), client.invalidateQueries({ queryKey: ["/api/v1/pricing/members"] })])
    if (res.data.problems.length) toast({ tone: "error", title: `Đã khoán cho ${res.data.members} người, còn ${res.data.problems.length} chỗ chưa lưu: ` + res.data.problems.slice(0, 3).join("; ") })
    else toast({ tone: "success", title: `Đã khoán ${changes.value.length} mức cho ${res.data.members} người` })
    ticked.value = new Set()
    bulkOpen.value = false
    picked.value = ""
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
// Điền nhanh takes the unit of the ticked campaigns; % and đ campaigns ticked together cannot share one number.
const fillKinds = computed(() => new Set(camps.value.filter((c) => chosen.value.has(c.id)).flatMap((c) => c.levels.map((l) => (bulkMode.value ? unitOf(c, l) : drafts[k(c, l)]?.kind ?? unitOf(c, l))))))
const fillMixed = computed(() => fillKinds.value.size > 1)
watch(fillKinds, (ks) => { if (ks.size === 1) bulk.kind = [...ks][0]! })
function fill() {
  if (fillMixed.value) return void toast({ tone: "error", title: "Các chiến dịch đã tick khác đơn vị (% và đ) — tick các chiến dịch cùng đơn vị để điền nhanh" })
  if (bulk.amount === null) return void toast({ tone: "error", title: "Nhập giá để điền" })
  let n = 0
  for (const c of camps.value) {
    if (!chosen.value.has(c.id)) continue
    for (const l of c.levels) {
      // Khoán hàng loạt always writes the admin's own price, so the first person's split lines are not skipped.
      const unit = bulkMode.value ? unitOf(c, l) : drafts[k(c, l)]?.kind ?? unitOf(c, l)
      if (unit !== bulk.kind) continue
      drafts[k(c, l)] = { kind: unit, amount: bulk.amount, first: twoParts(c) ? bulk.first : null, remove: false }
      n++
    }
  }
  toast({ tone: "success", title: `Đã điền ${n} dòng — bấm Lưu để ghi` })
}
// Phone (owner, 2026-10-12: no squeezed desktop): people list → one person's campaigns, each level a card row.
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
          <RateInput v-model="bulk.amount" :kind="bulk.kind" :placeholder="bulk.kind === 'percent' ? '3,5' : '80.000'" />
        </div>
        <button type="button" class="mx-btn mx-btn--soft mx-btn--sm" :disabled="!chosen.size || fillMixed" @click="fill">Điền cho {{ chosen.size }} chiến dịch đã chọn</button>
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
  <main v-else class="kh">
    <header class="kh-head">
      <div><span class="kh-eyebrow">TÀI CHÍNH</span><h1>Khoán hoa hồng</h1><p>Bấm một người để khoán giá từng chiến dịch. Tick nhiều người rồi bấm Khoán hàng loạt để khoán cùng một giá.</p></div>
      <div class="kh-actions">
        <button v-if="ticked.size" type="button" class="kh-button" @click="ticked = new Set()">Bỏ chọn {{ ticked.size }} người</button>
        <button type="button" class="kh-button kh-button--primary" :disabled="!ticked.size" @click="openBulk">Khoán hàng loạt{{ ticked.size ? ` (${ticked.size} người)` : "" }}</button>
      </div>
    </header>

    <section class="kh-totals" aria-label="Tổng hợp khoán">
      <article><span>Nhân sự</span><b>{{ totals.people }}</b><small>Trong phạm vi của bạn</small></article>
      <article><span>Đã có giá khoán / chia</span><b class="kh-good">{{ totals.priced }}</b><small>Người có ít nhất một chiến dịch</small></article>
      <article><span>Chưa khoán</span><b class="kh-warn">{{ totals.people - totals.priced }}</b><small>Đang nhận theo giá chung</small></article>
      <article><span>Lượt chiến dịch đã khoán</span><b>{{ totals.camps }}</b><small>Cộng theo từng người</small></article>
    </section>

    <section class="kh-filters" aria-label="Bộ lọc">
      <BiSlicer v-model="roleSel" label="Vai trò" :multiple="false" placeholder="Tất cả vai trò" :options="Object.entries(roleCounts).map(([r, n]) => ({ value: r, label: roleName[r] || r, count: n }))" />
      <label class="kh-check"><input v-model="onlyPriced" type="checkbox" /> Chỉ người đã khoán</label>
    </section>

    <section class="kh-records">
      <header>
        <h2>Danh sách nhân sự <span>{{ list.length }}</span></h2>
        <label class="kh-search"><Search :size="14" /><input v-model="q" type="search" aria-label="Tìm người" placeholder="Tìm tên, mã RD, email, quản lý" /></label>
      </header>
      <div class="kh-scroll">
        <table>
          <thead><tr><th class="kh-c"><input type="checkbox" :checked="pageTicked" aria-label="Chọn cả trang" @change="tickPage" /></th><th>Nhân sự</th><th>Vai trò</th><th>Quản lý</th><th>Email</th><th class="num">Chiến dịch đã khoán</th><th /></tr></thead>
          <tbody>
            <tr v-for="m in peoplePager.rows" :key="m.id" class="kh-row" :class="{ ticked: ticked.has(m.id) }" tabindex="0" @click="pick(m.id)" @keydown.enter="pick(m.id)">
              <td class="kh-c" @click.stop><input type="checkbox" :checked="ticked.has(m.id)" :aria-label="`Chọn ${m.name}`" @change="tick(m.id)" /></td>
              <td><b>{{ m.name || m.email }}</b> <small class="kh-code">{{ m.code }}</small></td>
              <td>{{ roleName[m.role] || m.role }}</td>
              <td>{{ m.manager || "—" }}</td>
              <td class="kh-muted">{{ m.email }}</td>
              <td class="num"><span v-if="m.priced" class="kh-state kh-state--ok">{{ m.priced }}</span><span v-else class="kh-muted">0</span></td>
              <td class="kh-go"><span>Khoán <ChevronRight :size="14" /></span></td>
            </tr>
            <tr v-if="members.data.value && !list.length"><td colspan="7" class="kh-empty">Không có ai khớp.</td></tr>
          </tbody>
        </table>
      </div>
      <footer><ListPager :pager="peoplePager" /></footer>
    </section>

    <!-- Khoán one person / many: a Power BI popup over the list (owner, 2026-11-07). -->
    <!-- Into the app frame (div.hub-astra), so the theme's own field styles reach the popup. -->
    <Teleport to="div.hub-astra">
      <div v-if="picked || bulkMode" class="khd" @mousedown.self="closeDlg">
        <section class="khd__card" role="dialog" aria-modal="true" :aria-label="bulkMode ? 'Khoán hàng loạt' : `Khoán cho ${person?.name || ''}`">
          <header class="khd__h">
            <div v-if="bulkMode"><h3>Khoán hàng loạt cho {{ ticked.size }} người</h3><p>{{ tickedPeople.slice(0, 8).map((p) => p.name).join(", ") }}<template v-if="ticked.size > 8"> và {{ ticked.size - 8 }} người khác</template></p><p class="khd__hint">Chỉ dòng có nhập mới được khoán, ghi là giá khoán riêng của từng người. Ai đứng dưới quản lý đã có giá ở chiến dịch thì vẫn nhận theo mức quản lý chia.</p></div>
            <div v-else><h3>{{ person?.name }}</h3><p>{{ [person?.code, roleName[person?.role || ""] || person?.role, person?.manager ? `Quản lý: ${person?.manager}` : "", person?.email].filter(Boolean).join(" · ") }}</p></div>
            <button type="button" class="khd__x" aria-label="Đóng" :disabled="saving" @click="closeDlg"><X :size="18" /></button>
          </header>

          <div class="khd__fill">
            <span class="khd__lbl">Điền nhanh cho <b>{{ chosen.size }}</b> chiến dịch đã tick</span>
            <span v-if="fillMixed" class="kh-state kh-state--bad">Đã tick cả chiến dịch % và đ</span>
            <span class="kh-ri"><RateInput v-model="bulk.amount" :kind="bulk.kind" :placeholder="bulk.kind === 'percent' ? 'Tổng, vd 3,7' : '80.000'" /></span>
            <span class="kh-ri kh-ri--sm"><RateInput v-model="bulk.first" :kind="bulk.kind" placeholder="Kỳ 1" /></span>
            <button type="button" class="kh-button" :disabled="!chosen.size || bulk.amount === null || fillMixed" @click="fill">Điền</button>
          </div>

          <div class="khd__body">
            <LoadingState v-if="view.isPending.value" />
            <ErrorState v-else-if="view.isError.value" title="Không tải được" :body="errorMessage(view.error.value, '')" />
            <table v-else class="khd__table">
              <thead>
                <tr><th class="kh-c"><input type="checkbox" :checked="allChosen" aria-label="Chọn mọi chiến dịch" @change="toggleAll" /></th><th>Chiến dịch / Mức</th><th class="num">Giá chung</th><th v-if="!bulkMode">Đang nhận</th><th>Giá khoán mới</th><th>Kỳ 1 · tuần</th><th class="num">Kỳ 2 · T+1</th><th /></tr>
              </thead>
              <tbody v-for="c in camps" :key="c.id" :class="{ paused: c.status !== 'active' }">
                <tr class="khd__camp">
                  <td class="kh-c"><input type="checkbox" :checked="chosen.has(c.id)" :aria-label="`Chọn ${c.name}`" @change="toggle(c.id)" /></td>
                  <td :colspan="bulkMode ? 6 : 7"><b>{{ c.name }}</b><span class="kh-code">{{ c.code }}</span><span v-if="twoParts(c)" class="kh-state kh-state--two">Chi 2 kỳ · tuần tối đa {{ capOf(c) }}%</span><span v-if="c.status !== 'active'" class="kh-state">Tạm dừng</span></td>
                </tr>
                <tr v-for="l in c.levels" :key="l.level" class="khd__line" :class="{ dirty: dirty(c, l), gone: drafts[k(c, l)]?.remove }">
                  <td />
                  <td class="khd__lvl">{{ l.level || "Mọi đơn" }}<small v-if="!bulkMode && splitting(l)">{{ person?.manager }} chia · tối đa {{ show(l.manager_rate!) }}</small></td>
                  <td class="num kh-muted">{{ general(c, l) }}</td>
                  <td v-if="!bulkMode"><span class="khd__now" :class="`src-${l.source || 'general'}`"><i />{{ l.effective ? nowText(l.effective, c) : general(c, l) }}</span><small class="khd__why">{{ why(l) }}</small></td>
                  <td>
                    <span v-if="drafts[k(c, l)]?.remove" class="kh-state kh-state--bad">{{ splitting(l) ? "Sẽ về 0" : "Sẽ về giá chung" }}</span>
                    <div v-else-if="drafts[k(c, l)]" class="khd__input">
                      <span class="kh-ri"><RateInput v-model="drafts[k(c, l)]!.amount" :kind="drafts[k(c, l)]!.kind" :placeholder="!bulkMode && splitting(l) ? 'Mức chia' : 'Giá khoán'" /></span>
                    </div>
                  </td>
                  <td><span v-if="twoParts(c) && drafts[k(c, l)] && !drafts[k(c, l)]!.remove" class="kh-ri kh-ri--sm"><RateInput v-model="drafts[k(c, l)]!.first" :kind="drafts[k(c, l)]!.kind" :placeholder="`Trống = ${capOf(c)}`" /></span><span v-else-if="!twoParts(c)" class="kh-muted">Một kỳ</span></td>
                  <td class="num">{{ twoParts(c) ? restOf(drafts[k(c, l)]) : "" }}</td>
                  <td class="kh-c">
                    <button v-if="!bulkMode && saved(l) && !drafts[k(c, l)]?.remove" type="button" class="kh-icon" :title="splitting(l) ? 'Bỏ mức chia (về 0)' : 'Bỏ giá khoán (về giá chung)'" @click="drafts[k(c, l)]!.remove = true"><Trash2 :size="15" /></button>
                    <button v-else-if="drafts[k(c, l)]?.remove" type="button" class="kh-icon" title="Hoàn tác" @click="drafts[k(c, l)]!.remove = false"><Undo2 :size="15" /></button>
                  </td>
                </tr>
              </tbody>
              <tbody v-if="!camps.length"><tr><td colspan="8" class="kh-empty">Chưa có chiến dịch nào.</td></tr></tbody>
            </table>
          </div>

          <footer class="khd__f">
            <span :class="{ on: changes.length }">{{ changes.length ? (bulkMode ? `${changes.length} mức sẽ khoán cho ${ticked.size} người` : `${changes.length} thay đổi chưa lưu`) : (bulkMode ? "Nhập giá ở các dòng cần khoán" : "Không có thay đổi") }}</span>
            <button type="button" class="kh-button" :disabled="!changes.length || saving" @click="reset">Bỏ thay đổi</button>
            <button type="button" class="kh-button kh-button--primary" :disabled="!changes.length || saving" @click="save">{{ bulkMode ? `Khoán cho ${ticked.size} người` : changes.length ? `Lưu ${changes.length} thay đổi` : "Lưu" }}</button>
          </footer>
        </section>
      </div>
    </Teleport>
  </main>
</template>
<style scoped>
/* Desktop = Power BI report (owner, 2026-11-07), same look as the Đối soát page: Segoe UI, square cards, thin lines. */
.kh { --kh-line: var(--hub-line, #e1dfdd); --kh-card: var(--hub-card, #fff); --kh-text: var(--hub-text, #252423); --kh-muted: var(--hub-muted, #605e5c); --kh-accent: var(--hub-accent, #118dff); --kh-on-accent: #fff; font: 13px/1.5 "Segoe UI", Arial, sans-serif; color: var(--kh-text); min-width: 0; display: grid; gap: 18px; padding: 8px 0 24px; }
html[data-ui="perspective"][data-mode="dark"] .kh, html[data-ui="perspective"][data-mode="dark"] .khd { --kh-on-accent: #111; }
.kh-head { display: flex; align-items: center; justify-content: space-between; gap: 20px; }
.kh-eyebrow { font-size: 10px; color: var(--kh-muted); letter-spacing: .12em; }
.kh-head h1 { margin: 4px 0 7px; font-size: 26px; font-weight: 600; letter-spacing: -.6px; color: var(--kh-text) !important; }
.kh-head p { margin: 0; color: var(--kh-muted); font-size: 12px; }
.kh-actions { display: flex; gap: 8px; flex-wrap: wrap; }
.kh-button { display: inline-flex; align-items: center; justify-content: center; gap: 6px; white-space: nowrap; min-height: 32px; padding: 6px 12px; border: 1px solid var(--kh-line); border-radius: 3px; background: var(--kh-card); color: var(--kh-text); font: inherit; font-size: 12px; font-weight: 600; cursor: pointer; }
.kh-button:hover:not(:disabled) { border-color: var(--kh-accent); }
.kh-button:disabled { opacity: .4; cursor: default; }
.kh-button--primary { border-color: var(--kh-accent); background: var(--kh-accent); color: var(--kh-on-accent); }
.kh-totals { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 14px; }
.kh-totals article { padding: 17px 20px; min-height: 100px; border: 1px solid var(--kh-line); background: var(--kh-card); display: flex; flex-direction: column; gap: 6px; }
.kh-totals article > span { font-size: 12px; color: var(--kh-muted); }
.kh-totals b { font-size: 25px; font-weight: 600; letter-spacing: -.5px; line-height: 1.4; }
.kh-totals small { font-size: 11px; color: var(--kh-muted); }
.kh-good { color: color-mix(in srgb, #107c41 70%, var(--kh-text)); }
.kh-warn { color: color-mix(in srgb, #c96a00 70%, var(--kh-text)); }
.kh-filters { display: flex; align-items: end; gap: 18px; flex-wrap: wrap; padding: 14px 17px; border: 1px solid var(--kh-line); background: var(--kh-card); }
.kh-filters > :first-child { width: 220px; }
.kh-check { display: inline-flex; align-items: center; gap: 8px; height: 32px; font-size: 12px; }
.kh input[type="checkbox"], .khd input[type="checkbox"] { width: 15px; height: 15px; accent-color: var(--kh-accent); cursor: pointer; }
.kh-records { min-width: 0; border: 1px solid var(--kh-line); background: var(--kh-card); }
.kh-records > header { display: flex; align-items: center; justify-content: space-between; gap: 15px; padding: 14px 17px; }
.kh-records h2 { margin: 0; font-size: 14px; font-weight: 600; color: var(--kh-text) !important; }
.kh-records h2 > span { margin-left: 6px; color: var(--kh-muted); font-size: 11px; font-weight: 400; }
.kh-search { display: flex; align-items: center; gap: 7px; border: 1px solid var(--kh-line); padding: 6px 9px; width: min(320px, 45%); color: var(--kh-muted); }
/* No :global() here: Vue drops what follows it and the rule landed on <html> (font-size 12px app-wide; owner,
   2026-11-07: "bấm vào tài chính là chữ nhỏ"). A plain ancestor selector stays scoped to the input. */
html[data-theme-ready="1"] .kh .kh-search input, .kh .kh-search input { min-width: 0; width: 100%; color: var(--kh-text); font: inherit; font-size: 12px; outline: 0; background: transparent !important; box-shadow: none !important; border: 0 !important; border-radius: 0 !important; padding: 0 !important; height: auto !important; }
.kh-scroll { overflow: auto; border-top: 1px solid var(--kh-line); }
.kh-scroll table, .khd__table { width: 100%; border-collapse: collapse; white-space: nowrap; font-size: 12px; }
.kh-scroll th, .khd__table th { position: sticky; top: 0; z-index: 1; background: var(--kh-card); font-weight: 600; text-align: left; padding: 11px 12px; border-bottom: 1px solid var(--kh-line); color: var(--kh-text); }
.kh-scroll td { padding: 11px 12px; border-bottom: 1px solid var(--kh-line); }
.kh-row { cursor: pointer; }
.kh-row:hover td, .kh-row:focus-visible td { background: color-mix(in srgb, var(--kh-accent) 6%, transparent); outline: 0; }
.kh-row.ticked td { background: color-mix(in srgb, var(--kh-accent) 10%, transparent); }
.kh-c { width: 36px; text-align: center !important; }
.num { text-align: right !important; font-variant-numeric: tabular-nums; }
.kh-code { margin-left: 6px; font-size: 11px; color: var(--kh-muted); font-family: ui-monospace, monospace; }
.kh-muted { color: var(--kh-muted); }
.kh-go { width: 90px; color: var(--kh-accent); font-weight: 600; text-align: right; white-space: nowrap; }
.kh-go span { display: inline-flex; align-items: center; gap: 2px; }
.kh-empty { text-align: center; padding: 36px !important; color: var(--kh-muted); }
.kh-records > footer { padding: 6px 17px 10px; }
.kh-state { display: inline-block; margin-left: 8px; padding: 2px 7px; border-radius: 3px; font-size: 11px; font-weight: 600; background: color-mix(in srgb, var(--kh-muted) 14%, transparent); color: var(--kh-muted); }
.kh-state--ok { margin: 0; min-width: 26px; text-align: center; background: color-mix(in srgb, #107c41 14%, transparent); color: color-mix(in srgb, #107c41 70%, var(--kh-text)); }
.kh-state--two { background: color-mix(in srgb, #0078d4 13%, transparent); color: color-mix(in srgb, #0078d4 65%, var(--kh-text)); }
.kh-state--bad { margin: 0; background: color-mix(in srgb, #d13438 13%, transparent); color: color-mix(in srgb, #d13438 70%, var(--kh-text)); }
/* popup */
.khd { --kh-line: var(--hub-line, #e1dfdd); --kh-card: var(--hub-card, #fff); --kh-text: var(--hub-text, #252423); --kh-muted: var(--hub-muted, #605e5c); --kh-accent: var(--hub-accent, #118dff); --kh-on-accent: #fff; position: fixed; inset: 0; z-index: 960; display: grid; place-items: center; padding: 16px; background: #00000059; font: 13px/1.5 "Segoe UI", Arial, sans-serif; color: var(--kh-text); }
.khd__card { display: flex; flex-direction: column; width: min(1180px, 100%); max-height: calc(100dvh - 40px); background: var(--kh-card); border-radius: 4px; box-shadow: 0 25.6px 57.6px #00000038, 0 4.8px 14.4px #0000002e; }
.khd__h { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; padding: 20px 24px 12px; }
.khd__h h3 { margin: 0; font-size: 20px; font-weight: 600; color: var(--kh-text) !important; }
.khd__h p { margin: 4px 0 0; font-size: 12.5px; color: var(--kh-muted); }
.khd__hint { max-width: 820px; color: color-mix(in srgb, #c96a00 65%, var(--kh-text)) !important; }
.khd__x { display: grid; place-items: center; width: 32px; height: 32px; border: 0; border-radius: 2px; background: transparent; color: var(--kh-muted); cursor: pointer; }
.khd__x:hover { background: color-mix(in srgb, var(--kh-text) 8%, transparent); }
.khd__fill { display: flex; align-items: center; gap: 8px; padding: 10px 24px; border-top: 1px solid var(--kh-line); border-bottom: 1px solid var(--kh-line); background: color-mix(in srgb, var(--kh-text) 3%, var(--kh-card)); }
.khd__lbl { margin-right: auto; font-size: 12px; color: var(--kh-muted); }
.khd__lbl b { color: var(--kh-text); }
.khd__body { overflow: auto; padding: 0 24px; min-height: 160px; }
.khd__table td { padding: 8px 12px; border-bottom: 1px solid var(--kh-line); vertical-align: middle; }
.khd__camp td { padding-top: 14px; background: color-mix(in srgb, var(--kh-accent) 5%, var(--kh-card)); }
.khd__camp b { font-size: 13px; font-weight: 600; }
.khd__lvl { font-weight: 600; }
.khd__lvl small, .khd__why { display: block; font-size: 11px; font-weight: 400; color: var(--kh-muted); }
.khd__now { display: inline-flex; align-items: center; gap: 6px; font-weight: 600; }
.khd__now i { width: 8px; height: 8px; border-radius: 50%; background: var(--dot); flex: none; }
.src-price { --dot: #16a34a; } .src-manager { --dot: #d97706; } .src-general { --dot: #94a3b8; }
.khd__input { display: flex; align-items: center; gap: 6px; }
.khd__line.dirty td { background: color-mix(in srgb, var(--kh-accent) 9%, transparent); }
.khd__line.gone td:not(:last-child) { color: var(--kh-muted); }
.khd__line.gone .khd__now { text-decoration: line-through; }
tbody.paused .khd__line { opacity: .6; }
.kh-unit { display: inline-flex; flex: none; padding: 2px; border: 1px solid var(--kh-line); border-radius: 3px; }
.kh-unit button { width: 28px; height: 26px; border: 0; border-radius: 2px; background: transparent; color: var(--kh-muted); font: inherit; font-weight: 700; cursor: pointer; }
.kh-unit button.on { background: var(--kh-accent); color: var(--kh-on-accent); }
.kh-ri { display: inline-flex; flex: 0 0 130px; width: 130px; }
.kh-ri--sm { flex-basis: 110px; width: 110px; }
.kh-ri :deep(.ri) { width: 100%; }
.kh-ri :deep(input) { height: 32px !important; font-size: 13px !important; border-radius: 3px !important; }
.kh-icon { display: grid; place-items: center; width: 30px; height: 30px; border: 1px solid var(--kh-line); border-radius: 3px; background: transparent; color: var(--kh-muted); cursor: pointer; }
.kh-icon:hover { color: #d13438; border-color: #d13438; }
.khd__f { display: flex; align-items: center; justify-content: flex-end; gap: 8px; padding: 14px 24px 18px; border-top: 1px solid var(--kh-line); }
.khd__f > span { margin-right: auto; font-size: 12.5px; color: var(--kh-muted); }
.khd__f > span.on { color: var(--kh-text); font-weight: 600; }
@media (max-width: 1100px) { .kh-totals { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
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
.kpp-edit { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; align-items: center; }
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
