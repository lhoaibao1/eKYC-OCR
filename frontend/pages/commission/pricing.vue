<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowLeft, ChevronRight, Search, Trash2, Undo2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { payoutLabel } from "~/lib/affiliate/present"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { toast } from "~/stores/toast"

// Khoán hoa hồng by person (owner, 2026-10-07): pick a member, see every campaign — and every level of a campaign
// that pays by level (TinVay High / Medium / Low) — with their price there, type what you want and press one Lưu.
// Under an AM / TeamLead with a rate a line is that manager's split for the person (the admin sets it for them).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type Rate = { kind: "fixed" | "percent"; amount: number }
type Member = { id: string; name: string; email: string; code: string; role: string; manager: string; priced: number }
type Level = { level: string; default: Rate | null; price: Rate | null; split: Rate | null; manager_rate: Rate | null; effective: Rate | null; source: "" | "price" | "manager" }
type Camp = { id: string; code: string; name: string; status: string; commission: unknown; levels: Level[] }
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
type Draft = { kind: Rate["kind"]; amount: number | null; remove: boolean }
const drafts = reactive<Record<string, Draft>>({})
const k = (c: Camp, l: Level) => `${c.id}|${l.level}`
function reset() {
  for (const key of Object.keys(drafts)) delete drafts[key]
  for (const c of camps.value) {
    for (const l of c.levels) {
      const r = saved(l)
      drafts[k(c, l)] = { kind: splitting(l) ? l.manager_rate!.kind : (r?.kind ?? l.default?.kind ?? "fixed"), amount: r?.amount ?? null, remove: false }
    }
  }
}
watch(camps, reset, { immediate: true })

const changes = computed(() => {
  const out: { campaign: string; level: string; split: boolean; remove: boolean; kind: string; amount: number }[] = []
  for (const c of camps.value) {
    for (const l of c.levels) {
      const d = drafts[k(c, l)]
      if (!d) continue
      const r = saved(l)
      const split = splitting(l)
      if ((d.remove || d.amount === null) && r) out.push({ campaign: c.id, level: l.level, split, remove: true, kind: r.kind, amount: 0 })
      else if (!d.remove && d.amount !== null && (!r || r.amount !== d.amount || r.kind !== d.kind)) out.push({ campaign: c.id, level: l.level, split, remove: false, kind: d.kind, amount: d.amount })
    }
  }
  return out
})
const dirty = (c: Camp, l: Level) => changes.value.some((x) => x.campaign === c.id && x.level === l.level)

const saving = ref(false)
async function save() {
  if (!changes.value.length) return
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
function pick(id: string) {
  if (id !== picked.value && changes.value.length && !window.confirm(`Còn ${changes.value.length} thay đổi chưa lưu. Bỏ qua và chuyển người?`)) return
  picked.value = id
}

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
const bulk = reactive<{ kind: Rate["kind"]; amount: number | null }>({ kind: "fixed", amount: null })
function fill() {
  if (bulk.amount === null) return void toast({ tone: "error", title: "Nhập giá để điền" })
  let n = 0
  for (const c of camps.value) {
    if (!chosen.value.has(c.id)) continue
    for (const l of c.levels) {
      if (splitting(l) && l.manager_rate!.kind !== bulk.kind) continue
      drafts[k(c, l)] = { kind: bulk.kind, amount: bulk.amount, remove: false }
      n++
    }
  }
  toast({ tone: "success", title: `Đã điền ${n} ô — bấm Lưu để ghi` })
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Tài chính" title="Khoán hoa hồng" description="Chọn một người, gõ giá ở các chiến dịch (chiến dịch nhiều mức như TinVay thì từng mức), rồi bấm Lưu một lần. Người nằm dưới AM / TeamLead đã có giá thì ô đó là mức quản lý chia cho họ (admin chia thay được); chưa chia thì 0. Để trống là nhận giá chung." />
    <div class="kp" :class="{ 'kp--open': picked }">
      <aside class="nova-card kp-people">
        <div class="kp-search"><Search :size="16" class="kp-search__icon" /><input v-model="q" class="kp-search__input h-9 w-full rounded-md border border-border bg-surface px-3 text-sm text-foreground placeholder:text-muted" placeholder="Tìm tên, mã RD, quản lý" /></div>
        <div class="kp-chips">
          <button type="button" :class="{ on: !roleFilter }" @click="roleFilter = ''">Tất cả</button>
          <button v-for="(n, r) in roleCounts" :key="r" type="button" :class="{ on: roleFilter === r }" @click="roleFilter = String(r)">{{ roleName[r] || r }} {{ n }}</button>
        </div>
        <LoadingState v-if="members.isPending.value" />
        <ul v-else class="kp-list">
          <li v-for="m in list" :key="m.id">
            <button type="button" :class="{ on: picked === m.id }" @click="pick(m.id)">
              <span class="kp-who"><b>{{ m.name || m.email }}</b><small>{{ [m.code, roleName[m.role] || m.role].filter(Boolean).join(" · ") }}</small></span>
              <span v-if="m.priced" class="kp-count" :title="`${m.priced} chiến dịch đã khoán / chia`">{{ m.priced }}</span>
              <ChevronRight :size="16" class="kp-go" />
            </button>
          </li>
          <li v-if="!list.length" class="kp-none">Không có ai khớp.</li>
        </ul>
      </aside>

      <section class="nova-card kp-detail">
        <EmptyState v-if="!picked" title="Chọn một người" body="Bấm vào một người ở danh sách bên trái để khoán giá cho họ ở các chiến dịch." />
        <template v-else>
          <header class="kp-head">
            <button type="button" class="kp-back" @click="pick('')"><ArrowLeft :size="16" /> Danh sách</button>
            <div>
              <h2>{{ person?.name }}</h2>
              <small>{{ [person?.code, roleName[person?.role || ""] || person?.role, person?.manager ? `Quản lý: ${person?.manager}` : ""].filter(Boolean).join(" · ") }}</small>
            </div>
          </header>

          <div class="kp-bulk">
            <label class="kp-check"><input type="checkbox" :checked="allChosen" @change="toggleAll" /> Chọn tất cả</label>
            <div class="kp-seg" role="group" aria-label="Đơn vị">
              <button type="button" :class="{ on: bulk.kind === 'fixed' }" @click="bulk.kind = 'fixed'">đ</button>
              <button type="button" :class="{ on: bulk.kind === 'percent' }" @click="bulk.kind = 'percent'">%</button>
            </div>
            <RateInput v-model="bulk.amount" :kind="bulk.kind" :placeholder="bulk.kind === 'percent' ? '3,5' : '80.000'" />
            <button type="button" class="btn" :disabled="!chosen.size" @click="fill">Điền cho {{ chosen.size }} chiến dịch</button>
          </div>

          <LoadingState v-if="view.isPending.value" />
          <ErrorState v-else-if="view.isError.value" title="Không tải được" :body="errorMessage(view.error.value, '')" />
          <ul v-else class="kp-camps">
            <li v-for="c in camps" :key="c.id" :class="{ paused: c.status !== 'active' }">
              <div class="kp-camp-head">
                <label class="kp-check"><input type="checkbox" :checked="chosen.has(c.id)" @change="toggle(c.id)" /></label>
                <b>{{ c.name }}</b>
                <small>{{ c.code }}</small>
                <span v-if="c.status !== 'active'" class="kp-paused">Tạm dừng</span>
              </div>
              <div v-for="l in c.levels" :key="l.level" class="kp-line" :class="{ set: saved(l), dirty: dirty(c, l), gone: drafts[k(c, l)]?.remove }">
                <span class="kp-level">{{ l.level || "Mọi đơn" }}</span>
                <span class="kp-general">Giá chung<b>{{ general(c, l) }}</b></span>
                <span class="kp-now">
                  <b :class="{ zero: l.effective && l.effective.amount === 0 }">{{ l.effective ? show(l.effective) : general(c, l) }}</b>
                  <small>{{ why(l) }}</small>
                </span>
                <span class="kp-edit">
                  <small v-if="splitting(l)" class="kp-mode">Chia thay {{ person?.manager }} · tối đa {{ show(l.manager_rate!) }}</small>
                  <span class="kp-edit-row">
                    <span v-if="!splitting(l)" class="kp-seg" role="group" aria-label="Đơn vị">
                      <button type="button" :class="{ on: drafts[k(c, l)]?.kind === 'fixed' }" @click="drafts[k(c, l)]!.kind = 'fixed'">đ</button>
                      <button type="button" :class="{ on: drafts[k(c, l)]?.kind === 'percent' }" @click="drafts[k(c, l)]!.kind = 'percent'">%</button>
                    </span>
                    <span v-else />
                    <RateInput v-if="drafts[k(c, l)]" v-model="drafts[k(c, l)]!.amount" :kind="drafts[k(c, l)]!.kind" :placeholder="splitting(l) ? 'Mức chia' : 'Giá khoán'" />
                    <button v-if="saved(l) && !drafts[k(c, l)]?.remove" type="button" class="kp-del" :title="splitting(l) ? 'Bỏ mức chia (về 0)' : 'Bỏ giá khoán (về giá chung)'" @click="drafts[k(c, l)]!.remove = true"><Trash2 :size="15" /></button>
                    <button v-else-if="drafts[k(c, l)]?.remove" type="button" class="kp-del" title="Giữ lại" @click="drafts[k(c, l)]!.remove = false"><Undo2 :size="15" /></button>
                    <span v-else />
                  </span>
                </span>
              </div>
            </li>
          </ul>

          <div class="kp-save" :class="{ on: changes.length }">
            <span>{{ changes.length ? `${changes.length} thay đổi chưa lưu` : "Không có thay đổi" }}</span>
            <button type="button" class="btn" :disabled="!changes.length || saving" @click="reset">Bỏ thay đổi</button>
            <button type="button" class="btn btn--primary" :disabled="!changes.length || saving" @click="save">{{ saving ? "Đang lưu…" : "Lưu" }}</button>
          </div>
        </template>
      </section>
    </div>
  </div>
</template>
<style scoped>
.kp { display: grid; grid-template-columns: minmax(260px, 340px) minmax(0, 1fr); gap: 16px; align-items: start; }
.kp-people { display: grid; gap: 10px; position: sticky; top: 88px; max-height: calc(100vh - 110px); grid-template-rows: auto auto minmax(0, 1fr); }
.kp-search { position: relative; }
.kp-search__icon { position: absolute; left: 13px; top: 50%; transform: translateY(-50%); color: var(--hub-muted, var(--color-body-subtle)); pointer-events: none; z-index: 1; }
.kp-search__input { width: 100% !important; padding-left: 38px !important; }
.kp-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.kp-chips button { padding: 4px 10px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .78rem; cursor: pointer; }
.kp-chips button.on { background: var(--hub-accent, #6d4aff); border-color: transparent; color: #fff; }
.kp-list { list-style: none; margin: 0; padding: 0; overflow: auto; display: grid; gap: 2px; align-content: start; }
.kp-list button { display: flex; align-items: center; gap: 8px; width: 100%; padding: 8px 10px; border: 0; border-radius: 10px; background: transparent; color: inherit; font: inherit; text-align: left; cursor: pointer; }
.kp-list button:hover { background: color-mix(in srgb, currentColor 6%, transparent); }
.kp-list button.on { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 14%, transparent); }
.kp-who { display: grid; flex: 1; min-width: 0; }
.kp-who b { font-size: .9rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.kp-who small, .kp-head small, .kp-now small, .kp-camp-head small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .76rem; }
.kp-count { min-width: 22px; padding: 1px 7px; border-radius: 999px; background: var(--hub-accent, #6d4aff); color: #fff; font-size: .72rem; text-align: center; }
.kp-go { color: var(--hub-muted, var(--color-body-subtle)); flex: none; }
.kp-none { padding: 10px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; }
.kp-detail { display: grid; gap: 14px; min-width: 0; }
.kp-head { display: flex; align-items: center; gap: 12px; }
.kp-head h2 { margin: 0; font-size: 1.1rem; color: var(--hub-text, inherit); }
.kp-back { display: none; align-items: center; gap: 4px; white-space: nowrap; flex: none; padding: 6px 12px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .85rem; cursor: pointer; }
.kp-bulk { display: grid; grid-template-columns: auto auto minmax(120px, 200px) auto; align-items: center; gap: 8px; padding: 10px 12px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 7%, transparent); justify-content: start; }
.kp-bulk .btn { width: auto !important; white-space: nowrap; }
.kp-check { display: inline-flex; align-items: center; gap: 6px; font-size: .86rem; cursor: pointer; }
.kp-check input { width: 16px; height: 16px; accent-color: var(--hub-accent, #6d4aff); }
.kp-seg { display: inline-flex; padding: 3px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); flex: none; }
.kp-seg button { min-width: 34px; padding: 5px 10px; border: 0; border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .85rem; cursor: pointer; }
.kp-seg button.on { background: var(--hub-accent, #6d4aff); color: #fff; font-weight: 600; }
.kp-camps { list-style: none; margin: 0; padding: 0; display: grid; gap: 10px; }
.kp-camps > li { display: grid; gap: 6px; padding: 10px 12px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 12px; }
.kp-camps > li.paused { opacity: .75; }
.kp-camp-head { display: flex; align-items: center; gap: 10px; min-width: 0; }
.kp-camp-head b { font-size: .95rem; overflow-wrap: anywhere; }
.kp-paused { padding: 1px 8px; border-radius: 999px; background: color-mix(in srgb, currentColor 12%, transparent); font-size: .7rem; }
.kp-line { display: grid; grid-template-columns: 90px minmax(110px, .8fr) minmax(130px, .9fr) minmax(0, 1.6fr); gap: 12px; align-items: center; padding: 6px 8px 6px 34px; border-radius: 10px; }
.kp-line.set { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 5%, transparent); }
.kp-line.dirty { background: color-mix(in srgb, #f59e0b 12%, transparent); }
.kp-line.gone .kp-now b { text-decoration: line-through; }
.kp-level { font-weight: 600; font-size: .86rem; }
.kp-general { display: grid; font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); }
.kp-general b { font-size: .86rem; color: var(--hub-text, inherit); font-weight: 500; }
.kp-now { display: grid; min-width: 0; }
.kp-now .zero { color: #d97706; }
.kp-edit { display: grid; gap: 4px; min-width: 0; }
.kp-mode { font-size: .74rem; color: var(--hub-accent, #6d4aff); }
.kp-edit-row { display: grid; grid-template-columns: 86px minmax(0, 1fr) 34px; align-items: center; gap: 6px; }
.kp-del { display: grid; place-items: center; width: 34px; height: 34px; border-radius: 10px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; cursor: pointer; }
.kp-save { position: sticky; bottom: 12px; display: flex; align-items: center; justify-content: flex-end; gap: 8px; padding: 10px 12px; border-radius: 14px; border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-surface, var(--color-surface, #fff)); box-shadow: 0 8px 24px rgba(15, 23, 42, .12); z-index: 5; }
.kp-save span { flex: 1; font-size: .88rem; color: var(--hub-muted, var(--color-body-subtle)); }
.kp-save.on span { color: #b45309; font-weight: 600; }
.kp-save .btn { width: auto !important; }
@media (max-width: 900px) {
  .kp { grid-template-columns: 1fr; }
  .kp-people { position: static; max-height: none; }
  .kp--open .kp-people { display: none; }
  .kp:not(.kp--open) .kp-detail { display: none; }
  .kp-back { display: inline-flex; }
  .kp-bulk { grid-template-columns: auto auto minmax(0, 1fr); }
  .kp-bulk .btn { grid-column: 1 / -1; }
  .kp-line { grid-template-columns: 1fr 1fr; padding-left: 8px; }
  .kp-line .kp-level, .kp-line .kp-edit { grid-column: 1 / -1; }
}
</style>
