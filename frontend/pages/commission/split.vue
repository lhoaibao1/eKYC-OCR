<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Network, Save, Undo2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { toast } from "~/stores/toast"

// Chia hoa hồng (owner, 2026-10-07): an AM / TeamLead passes part of their rate on a campaign to each member
// directly under them — never more than they get. The member earns that, 0 until it is set; the AM / TeamLead keeps
// the difference when the order is approved.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type Rate = { kind: "fixed" | "percent"; amount: number }
type Member = { id: string; name: string; email: string; code: string; role: string; rate: Rate | null }
type Campaign = { id: string; code: string; name: string; level: string; my_rate: Rate; members: Member[] }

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
const ck = (c: Campaign) => `${c.id}|${c.level}`
const k = (c: string, m: string) => `${c}:${m}`
watch(
  campaigns,
  (list) => {
    for (const c of list) {
      for (const m of c.members) drafts[k(ck(c), m.id)] = m.rate?.amount ?? null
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
    const res = await api<{ data: { campaigns: Campaign[] } }>(`/api/v1/commission-split/${c.id}/${m.id}`, { method: "PUT", body: { kind: c.my_rate.kind, amount, level: c.level } })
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
function keep(c: Campaign, m: Member) {
  return m.rate ? (c.my_rate.kind === "percent" ? `${pct.format((c.my_rate.amount - m.rate.amount) / 100)} %` : formatMinor(c.my_rate.amount - m.rate.amount)) : show(c.my_rate)
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Tài chính" title="Chia hoa hồng" description="Chia lại mức bạn nhận ở mỗi chiến dịch cho người trực tiếp dưới bạn, không cao hơn mức của bạn. Người được chia nhận đúng mức đó (chưa chia thì 0); bạn hưởng phần chênh lệch khi đơn của họ được duyệt." />
    <LoadingState v-if="query.isPending.value" />
    <ErrorState v-else-if="query.isError.value" title="Không tải được" :body="errorMessage(query.error.value, '')" />
    <EmptyState
      v-else-if="!campaigns.length"
      title="Chưa có chiến dịch để chia"
      body="Admin chưa đặt giá AM / TeamLead cho chiến dịch nào có bạn trong nhánh, hoặc bạn chưa được chia từ cấp trên."
    />
    <section v-for="c in campaigns" :key="ck(c)" class="nova-card cs">
      <header class="cs__head">
        <span class="cs__icon"><Network :size="18" /></span>
        <div class="cs__title">
          <h2>{{ c.name }}<span v-if="c.level" class="cs__level">{{ c.level }}</span></h2>
          <small>{{ c.code }}</small>
        </div>
        <div class="cs__mine">Mức của bạn <b>{{ show(c.my_rate) }}</b><small>{{ unit(c.my_rate) }}</small></div>
      </header>
      <p v-if="!c.members.length" class="cs__none">Chưa có ai trực tiếp dưới bạn.</p>
      <div v-else class="cs__list">
        <div v-for="m in c.members" :key="m.id" class="cs__row">
          <div class="cs__who">
            <b>{{ m.name || m.email }}</b>
            <small>{{ [m.code, roleName[m.role] || m.role].filter(Boolean).join(" · ") }}</small>
          </div>
          <div class="cs__now">
            <span>Đang nhận <b :class="{ 'cs__zero': !m.rate }">{{ show(m.rate) }}</b></span>
            <span>Bạn giữ <b>{{ keep(c, m) }}</b></span>
          </div>
          <div class="cs__edit">
            <RateInput v-model="drafts[k(ck(c), m.id)]" :kind="c.my_rate.kind" :placeholder="c.my_rate.kind === 'percent' ? '2,5' : '60.000'" @keyup.enter="save(c, m)" />
            <button type="button" class="btn btn--primary" :disabled="busy === k(ck(c), m.id)" @click="save(c, m)"><Save :size="15" /> Lưu</button>
            <button v-if="m.rate" type="button" class="btn" title="Bỏ mức chia (về 0)" :disabled="busy === k(ck(c), m.id)" @click="clear(c, m)"><Undo2 :size="15" /></button>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
<style scoped>
.cs { display: grid; gap: 12px; }
.cs__head { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.cs__icon { display: grid; place-items: center; width: 36px; height: 36px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); flex: none; }
.cs__title { flex: 1; min-width: 0; }
.cs__title h2 { margin: 0; font-size: 1rem; }
.cs__title small, .cs__who small, .cs__mine small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .78rem; }
.cs__mine { display: grid; justify-items: end; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.cs__mine b { font-size: 1.05rem; color: var(--hub-text, inherit); }
.cs__none { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .9rem; }
.cs__list { display: grid; gap: 8px; }
.cs__row { display: grid; grid-template-columns: minmax(160px, 1.2fr) minmax(160px, 1fr) minmax(260px, 1.3fr); gap: 12px; align-items: center; padding: 10px 12px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 12px; }
.cs__who { display: grid; min-width: 0; }
.cs__who b { overflow-wrap: anywhere; }
.cs__now { display: grid; gap: 2px; font-size: .84rem; color: var(--hub-muted, var(--color-body-subtle)); }
.cs__now b { color: var(--hub-text, inherit); }
.cs__now b.cs__zero { color: #d97706; }
.cs__edit { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; gap: 6px; align-items: center; }
.cs__level { margin-left: 8px; padding: 1px 8px; border-radius: 999px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 14%, transparent); color: var(--hub-accent, #6d4aff); font-size: .75rem; font-weight: 600; }
.cs__edit :deep(input) { min-width: 0; }
.cs__unit { color: var(--hub-muted, var(--color-body-subtle)); }
.cs__edit .btn { display: inline-flex; gap: 4px; align-items: center; white-space: nowrap; }
@media (max-width: 720px) {
  .cs__row { grid-template-columns: 1fr; gap: 8px; }
  .cs__mine { justify-items: start; }
}
</style>
