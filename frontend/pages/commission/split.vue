<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ChevronDown, Save, Undo2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { toast } from "~/stores/toast"

// Chia hoa hồng (owner, 2026-10-07): an AM / TeamLead passes part of their rate on a campaign to each member
// directly under them — never more than they get. The member earns that, 0 until it is set; the AM / TeamLead keeps
// the difference when the order is approved.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type Rate = { kind: "fixed" | "percent"; amount: number; first?: number | null }
type Member = { id: string; name: string; email: string; code: string; role: string; rate: Rate | null }
type Campaign = { id: string; code: string; name: string; level: string; my_rate: Rate; first_bps?: number; members: Member[] }

const client = useQueryClient()
const key = ["/api/v1/commission-split"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: { campaigns: Campaign[] } }>("/api/v1/commission-split") })
const campaigns = computed(() => query.data.value?.data.campaigns ?? [])
const roleName: Record<string, string> = { am: "AM", team_lead: "TeamLead", publisher: "Publisher", dsa: "DSA", tsa: "TSA", hod: "HOD" }

const pct = new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 2 })
function show(r: Rate | null | undefined) {
  if (!r) return "Chưa chia (0)"
  return r.kind === "percent" ? `${pct.format(r.amount / 100)} %` : formatMinor(r.amount)
}
function unit(r: Rate) {
  return r.kind === "percent" ? "trên giá trị đơn" : "mỗi đơn"
}

// Inputs keyed by campaign level and member, filled from what is saved.
const drafts = reactive<Record<string, number | null>>({})
// Kỳ 1 typed per member on a campaign paid in two parts (owner, 2026-10-31: "AM/TL nó set quyết định chi bao nhiêu %
// và nhận bao nhiêu % cho 2 kỳ chi"); kỳ 2 is the rest. Backend checks nobody gets more than their manager per kỳ.
const firsts = reactive<Record<string, number | null>>({})
const ck = (c: Campaign) => `${c.id}|${c.level}`
const k = (c: string, m: string) => `${c}:${m}`
watch(
  campaigns,
  (list) => {
    for (const c of list) {
      for (const m of c.members) {
        drafts[k(ck(c), m.id)] = m.rate?.amount ?? null
        firsts[k(ck(c), m.id)] = m.rate?.first ?? null
      }
    }
  },
  { immediate: true },
)

const busy = ref("")
async function save(c: Campaign, m: Member) {
  const amount = drafts[k(ck(c), m.id)]
  if (amount === null || amount === undefined) {
    toast({ tone: "error", title: "Nhập mức chia hợp lệ" })
    return
  }
  if (amount > c.my_rate.amount) {
    toast({ tone: "error", title: `Không chia cao hơn mức bạn nhận (${show(c.my_rate)})` })
    return
  }
  busy.value = k(ck(c), m.id)
  try {
    const first = twoParts(c) ? (firsts[k(ck(c), m.id)] ?? null) : null
    if (first !== null && first > amount) throw new Error("Kỳ 1 lớn hơn tổng mức chia")
    const res = await api<{ data: { campaigns: Campaign[] } }>(`/api/v1/commission-split/${c.id}/${m.id}`, { method: "PUT", body: { kind: c.my_rate.kind, amount, first, level: c.level } })
    client.setQueryData(key, res)
    toast({ tone: "success", title: `Đã chia cho ${m.name}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = ""
  }
}
async function clear(c: Campaign, m: Member) {
  busy.value = k(ck(c), m.id)
  try {
    const res = await api<{ data: { campaigns: Campaign[] } }>(`/api/v1/commission-split/${c.id}/${m.id}?level=${encodeURIComponent(c.level)}`, { method: "DELETE" })
    client.setQueryData(key, res)
    toast({ tone: "success", title: `Đã bỏ mức chia của ${m.name}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không bỏ được") })
  } finally {
    busy.value = ""
  }
}
// Phone (concept M11, 2026-10-11): search, one card per campaign that opens, and one "Lưu" for every rate changed.
const phone = usePhone()
const q = ref("")
const opened = ref<string>("")
const shownCampaigns = computed(() => {
  const n = q.value.trim().toLowerCase()
  return n ? campaigns.value.filter((c) => `${c.name} ${c.code} ${c.level}`.toLowerCase().includes(n)) : campaigns.value
})
watch(campaigns, (list) => { if (!opened.value && list[0]) opened.value = ck(list[0]) }, { immediate: true })
const changed = computed(() => {
  const out: { c: Campaign; m: Member }[] = []
  for (const c of campaigns.value) for (const m of c.members) {
    const d = drafts[k(ck(c), m.id)]
    if ((d ?? null) !== (m.rate?.amount ?? null) || (twoParts(c) && (firsts[k(ck(c), m.id)] ?? null) !== (m.rate?.first ?? null))) out.push({ c, m })
  }
  return out
})
async function saveAll() {
  for (const { c, m } of changed.value) {
    const d = drafts[k(ck(c), m.id)]
    if (d === null || d === undefined) await clear(c, m)
    else await save(c, m)
  }
}
const twoParts = (c: Campaign) => (c.first_bps ?? 0) > 0
const fmt = (c: Campaign, v: number) => (c.my_rate.kind === "percent" ? `${pct.format(v / 100)} %` : formatMinor(v))
// My own two parts: my kỳ 1 is what was set for me, else the plan's cap.
function myFirst(c: Campaign) {
  const r = c.my_rate
  if (r.first !== undefined && r.first !== null) return Math.min(r.first, r.amount)
  return r.kind === "percent" ? Math.min(r.amount, c.first_bps ?? r.amount) : r.amount
}
function memberParts(c: Campaign, m: Member) {
  const a = drafts[k(ck(c), m.id)]
  if (a === null || a === undefined) return null
  const f = firsts[k(ck(c), m.id)]
  const k1 = f === null || f === undefined ? (c.my_rate.kind === "percent" ? Math.min(a, c.first_bps ?? a) : a) : f
  return { k1, k2: a - k1 }
}
function keepParts(c: Campaign, m: Member) {
  const p = memberParts(c, m)
  const m1 = myFirst(c), m2 = c.my_rate.amount - m1
  return p ? { k1: m1 - p.k1, k2: m2 - p.k2 } : { k1: m1, k2: m2 }
}
// Chia hàng loạt: tick members of one campaign, one rate (and kỳ 1) for all of them.
const pickedM = reactive<Record<string, Set<string>>>({})
const bulkRate = reactive<Record<string, { amount: number | null; first: number | null }>>({})
const pickSet = (c: Campaign) => (pickedM[ck(c)] ??= new Set())
function pickM(c: Campaign, id: string) { const s2 = new Set(pickSet(c)); if (s2.has(id)) s2.delete(id); else s2.add(id); pickedM[ck(c)] = s2 }
function pickAllM(c: Campaign) { pickedM[ck(c)] = pickSet(c).size === c.members.length ? new Set() : new Set(c.members.map((m) => m.id)) }
const bulkOf = (c: Campaign) => (bulkRate[ck(c)] ??= { amount: null, first: null })
async function applyBulk(c: Campaign) {
  const b = bulkOf(c), ids = [...pickSet(c)]
  if (!ids.length || b.amount === null) return
  if (b.amount > c.my_rate.amount) return void toast({ tone: "error", title: `Không chia cao hơn mức bạn nhận (${show(c.my_rate)})` })
  busy.value = ck(c)
  try {
    const res = await api<{ data: { campaigns: Campaign[] } }>("/api/v1/commission-split/bulk", { method: "PUT", body: { campaign: c.id, level: c.level, members: ids, kind: c.my_rate.kind, amount: b.amount, first: twoParts(c) ? b.first : null } })
    client.setQueryData(key, res)
    pickedM[ck(c)] = new Set()
    toast({ tone: "success", title: `Đã chia cho ${ids.length} người` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không chia được") })
  } finally {
    busy.value = ""
  }
}
function keep(c: Campaign, m: Member) {
  return m.rate ? (c.my_rate.kind === "percent" ? `${pct.format((c.my_rate.amount - m.rate.amount) / 100)} %` : formatMinor(c.my_rate.amount - m.rate.amount)) : show(c.my_rate)
}
</script>
<template>
  <div v-if="phone" class="mx-page mx-page--bar">
    <MxHero title="Chia hoa hồng" sub="Chia mức của bạn cho người trực tiếp dưới bạn" fallback="/menu" />
    <div class="mx-body">
      <label v-if="campaigns.length > 3" class="mx-search"><input v-model="q" type="text" inputmode="search" enterkeyhint="search" autocomplete="off" autocorrect="off" spellcheck="false" placeholder="Tìm chiến dịch" aria-label="Tìm chiến dịch" /></label>
      <p v-if="query.isError.value" class="mx-empty">{{ errorMessage(query.error.value, "Không tải được") }}</p>
      <p v-else-if="query.data.value && !campaigns.length" class="mx-empty">Chưa có chiến dịch để chia: Admin chưa đặt giá cho chiến dịch nào có bạn trong nhánh, hoặc bạn chưa được chia từ cấp trên.</p>
      <section v-for="c in shownCampaigns" :key="ck(c)" class="mx-card csm">
        <button type="button" class="csm__head" :aria-expanded="opened === ck(c)" @click="opened = opened === ck(c) ? '' : ck(c)">
          <span><b>{{ c.name }}<em v-if="c.level"> · {{ c.level }}</em></b><small>Mức của bạn <strong>{{ show(c.my_rate) }}</strong> {{ unit(c.my_rate) }}</small></span>
          <ChevronDown :size="18" class="csm__chev" />
        </button>
        <template v-if="opened === ck(c)">
          <p v-if="!c.members.length" class="mx-note">Chưa có ai trực tiếp dưới bạn.</p>
          <div v-for="m in c.members" :key="m.id" class="mx-row csm__row">
            <span class="mx-row__main"><b>{{ m.name || m.email }}</b><small>{{ roleName[m.role] || m.role }} · bạn giữ {{ keep(c, m) }}</small></span>
            <span class="csm__in"><RateInput v-model="drafts[k(ck(c), m.id)]" :kind="c.my_rate.kind" :placeholder="c.my_rate.kind === 'percent' ? '0' : '0'" /></span>
          </div>
        </template>
      </section>
      <p class="mx-note">Không chia cao hơn mức của bạn. Chưa chia thì người đó nhận 0; bạn hưởng phần chênh lệch khi đơn của họ được duyệt. Xóa trống ô để bỏ mức chia.</p>
    </div>
    <div class="mx-actionbar"><button type="button" class="mx-btn" :disabled="!changed.length || Boolean(busy)" @click="saveAll">{{ changed.length ? `Lưu ${changed.length} thay đổi` : "Lưu mức chia" }}</button></div>
  </div>
  <div v-else class="ch">
    <header class="ch-top">
      <p class="ch-eyebrow">Tài chính</p>
      <h1>Chia hoa hồng</h1>
      <p class="ch-sub">Chia mức bạn nhận ở mỗi chiến dịch cho người trực tiếp dưới bạn, không cao hơn mức của bạn; bạn giữ phần chênh lệch. Chiến dịch chi 2 kỳ thì chọn luôn mỗi người nhận bao nhiêu ở kỳ 1 (tuần), phần còn lại vào kỳ 2 (T+1).</p>
    </header>
    <LoadingState v-if="query.isPending.value" />
    <ErrorState v-else-if="query.isError.value" title="Không tải được" :body="errorMessage(query.error.value, '')" />
    <EmptyState v-else-if="!campaigns.length" title="Chưa có chiến dịch để chia" body="Admin chưa khoán giá cho bạn ở chiến dịch nào, hoặc bạn chưa được cấp trên chia." />
    <section v-for="c in campaigns" :key="ck(c)" class="ch-card">
      <header class="ch-head">
        <div class="ch-title"><h2>{{ c.name }}<span v-if="c.level" class="ch-tag">{{ c.level }}</span><span v-if="twoParts(c)" class="ch-tag ch-tag--two">Chi 2 kỳ</span></h2><small>{{ c.code }}</small></div>
        <div class="ch-mine">
          <span>Mức của bạn</span><b>{{ show(c.my_rate) }}</b>
          <small v-if="twoParts(c)">Kỳ 1 {{ fmt(c, myFirst(c)) }} · Kỳ 2 {{ fmt(c, c.my_rate.amount - myFirst(c)) }}</small>
          <small v-else>{{ unit(c.my_rate) }}</small>
        </div>
      </header>
      <p v-if="!c.members.length" class="ch-none">Chưa có ai trực tiếp dưới bạn.</p>
      <template v-else>
        <div class="ch-bulk">
          <label class="ch-check"><input type="checkbox" :checked="pickSet(c).size === c.members.length" @change="pickAllM(c)" /> Chọn tất cả</label>
          <span class="ch-bulk__lbl">Chia hàng loạt cho {{ pickSet(c).size }} người</span>
          <RateInput v-model="bulkOf(c).amount" :kind="c.my_rate.kind" :placeholder="c.my_rate.kind === 'percent' ? 'Tổng, vd 3,3' : '60.000'" />
          <RateInput v-if="twoParts(c)" v-model="bulkOf(c).first" :kind="c.my_rate.kind" placeholder="Kỳ 1" />
          <button type="button" class="ch-btn" :disabled="!pickSet(c).size || bulkOf(c).amount === null || busy === ck(c)" @click="applyBulk(c)">Áp dụng</button>
        </div>
        <table class="ch-table">
          <thead><tr><th class="ch-c-check" /><th>Thành viên</th><th>Đang nhận</th><th>Mức chia</th><th v-if="twoParts(c)">Kỳ 1 · tuần</th><th v-if="twoParts(c)">Kỳ 2 · T+1</th><th>Bạn giữ</th><th /></tr></thead>
          <tbody>
            <tr v-for="m in c.members" :key="m.id" :class="{ dirty: changed.some((x) => x.c === c && x.m === m) }">
              <td class="ch-c-check"><input type="checkbox" :checked="pickSet(c).has(m.id)" :aria-label="`Chọn ${m.name}`" @change="pickM(c, m.id)" /></td>
              <td><b>{{ m.name || m.email }}</b><small>{{ [m.code, roleName[m.role] || m.role].filter(Boolean).join(" · ") }}</small></td>
              <td><span class="ch-now" :class="{ zero: !m.rate }">{{ m.rate ? show(m.rate) : "Chưa chia (0)" }}</span></td>
              <td><RateInput v-model="drafts[k(ck(c), m.id)]" :kind="c.my_rate.kind" :placeholder="c.my_rate.kind === 'percent' ? '3,3' : '60.000'" @keyup.enter="save(c, m)" /></td>
              <td v-if="twoParts(c)"><RateInput v-model="firsts[k(ck(c), m.id)]" :kind="c.my_rate.kind" :placeholder="`≤ ${fmt(c, myFirst(c))}`" /></td>
              <td v-if="twoParts(c)" class="ch-muted">{{ memberParts(c, m) ? fmt(c, memberParts(c, m)!.k2) : "—" }}</td>
              <td class="ch-keep"><template v-if="twoParts(c)">{{ fmt(c, keepParts(c, m).k1) }} + {{ fmt(c, keepParts(c, m).k2) }}</template><template v-else>{{ keep(c, m) }}</template></td>
              <td class="ch-act">
                <button type="button" class="ch-btn ch-btn--primary" :disabled="busy === k(ck(c), m.id)" @click="save(c, m)"><Save :size="14" /> Lưu</button>
                <button v-if="m.rate" type="button" class="ch-icon" title="Bỏ mức chia (về 0)" :disabled="busy === k(ck(c), m.id)" @click="clear(c, m)"><Undo2 :size="14" /></button>
              </td>
            </tr>
          </tbody>
        </table>
      </template>
    </section>
  </div>
</template>
<style scoped>
.ch { display: grid; gap: 16px; --ch-line: var(--hub-line, rgba(255,255,255,.08)); --ch-card: var(--hub-card, #14111f); --ch-text: var(--hub-text, #f4f3fa); --ch-muted: var(--hub-muted, #a29db8); --ch-accent: var(--hub-accent, #7c5cff); }
.ch-eyebrow { margin: 0 0 4px; font-size: 11px; font-weight: 700; letter-spacing: .12em; text-transform: uppercase; color: var(--ch-muted); }
.ch-top h1 { margin: 0; font-size: 28px; font-weight: 800; color: var(--ch-text) !important; }
.ch-sub { margin: 6px 0 0; max-width: 760px; font-size: 13.5px; line-height: 1.55; color: var(--ch-muted); }
.ch-card { background: var(--ch-card); border: 1px solid var(--ch-line); border-radius: 16px; overflow: hidden; }
.ch-head { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 16px 18px; border-bottom: 1px solid var(--ch-line); }
.ch-title h2 { margin: 0; display: flex; align-items: center; gap: 8px; font-size: 16px; font-weight: 800; color: var(--ch-text) !important; }
.ch-title small { font-size: 12px; color: var(--ch-muted); }
.ch-tag { padding: 2px 8px; border-radius: 999px; background: color-mix(in srgb, var(--ch-accent) 20%, transparent); color: var(--ch-text); font-size: 11px; font-weight: 700; }
.ch-tag--two { background: color-mix(in srgb, #38bdf8 18%, transparent); color: #7dd3fc; }
.ch-mine { display: grid; justify-items: end; font-size: 12px; color: var(--ch-muted); }
.ch-mine b { font-size: 20px; font-weight: 800; color: var(--ch-text); }
.ch-none { margin: 0; padding: 16px 18px; color: var(--ch-muted); }
.ch-bulk { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; padding: 10px 18px; border-bottom: 1px solid var(--ch-line); background: color-mix(in srgb, var(--ch-text) 3%, transparent); }
.ch-bulk__lbl { margin-right: auto; font-size: 12.5px; font-weight: 600; color: var(--ch-muted); }
.ch-bulk :deep(input:not([type="checkbox"])) { width: 130px; }
.ch-check { display: flex; align-items: center; gap: 6px; font-size: 12.5px; color: var(--ch-muted); }
.ch-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.ch-table th { padding: 10px 10px; border-bottom: 1px solid var(--ch-line); color: var(--ch-muted); font-size: 11.5px; font-weight: 700; letter-spacing: .04em; text-transform: uppercase; text-align: left; white-space: nowrap; }
.ch-table td { padding: 8px 10px; border-bottom: 1px solid var(--ch-line); vertical-align: middle; color: var(--ch-text); }
.ch-table tr:last-child td { border-bottom: 0; }
.ch-table td small { display: block; font-size: 11.5px; color: var(--ch-muted); }
.ch-table tr.dirty td { background: color-mix(in srgb, var(--ch-accent) 8%, transparent); }
.ch-table :deep(input:not([type="checkbox"])) { width: 104px; height: 34px; }
.ch-table input[type="checkbox"], .ch-list input[type="checkbox"], .ch-bulk input[type="checkbox"], .ch-tickall input[type="checkbox"] { width: 16px; height: 16px; accent-color: var(--ch-accent); }
.ch-c-check { width: 36px; text-align: center !important; }
.ch-now { font-weight: 700; white-space: nowrap; }
.ch-now.zero { color: #f59e0b; }
.ch-muted { color: var(--ch-muted) !important; white-space: nowrap; }
.ch-keep { font-weight: 700; color: #4ade80 !important; white-space: nowrap; }
.ch-act { display: flex; gap: 6px; justify-content: flex-end; }
.ch-btn { display: inline-flex; align-items: center; gap: 6px; height: 34px; padding: 0 12px; border: 1px solid var(--ch-line); border-radius: 10px; background: transparent; color: var(--ch-text); font: inherit; font-size: 13px; font-weight: 700; cursor: pointer; }
.ch-btn:disabled { opacity: .45; cursor: default; }
.ch-btn--primary { border-color: transparent; background: var(--ch-accent); color: #fff; }
.ch-icon { display: grid; place-items: center; width: 34px; height: 34px; border: 1px solid var(--ch-line); border-radius: 10px; background: transparent; color: var(--ch-muted); cursor: pointer; }
.csm { gap: 4px; }
.csm__head { display: flex; align-items: center; gap: 10px; width: 100%; padding: 0; border: 0; background: none; color: inherit; font: inherit; text-align: left; cursor: pointer; }
.csm__head > span { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.csm__head b { font-size: 14.5px; color: var(--mx-text); }
.csm__head em { font-style: normal; color: var(--mx-violet); }
.csm__head small { font-size: 12px; color: var(--mx-muted); }
.csm__head strong { color: var(--mx-violet); }
.csm__chev { color: var(--mx-muted); transition: transform .2s; }
.csm__head[aria-expanded="true"] .csm__chev { transform: rotate(180deg); }
.csm__row { gap: 10px; }
.csm__in { width: 120px; flex-shrink: 0; }
.csm__in :deep(input) { min-width: 0; height: 42px; font-weight: 800; }
</style>
