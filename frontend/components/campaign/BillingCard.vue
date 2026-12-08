<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { CalendarClock, Plus, Save, Trash2, TrendingUp } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { formatMinor } from "~/lib/format/money"

// Doanh thu & đối soát (owner, 2026-10-01): how the partner pays this project — per order (CPS/CPA/CPL) or a % of
// revenue, at levels that rise with the volume reached in the period — plus when it is reconciled and paid. The
// table below estimates each period from the orders actually recorded.
const props = defineProps<{ projectId: string }>()
type Tier = { from: number; value: number }
type Billing = {
  kind: string; unit: string; basis: string; tier_mode: string; count_status: string; tiers: Tier[]
  category_field: string; category_rates: { category: string; unit: string; value: number }[]
  period: string; reconcile_day: number; payment_days: number; payment_day: number; invoice: boolean; note: string
}
type Period = {
  label: string; from: string; to: string; reconcile: string; pay_by: string
  orders: number; approved: number; hold: number; pending: number; rejected: number; counted: number
  revenue: number; revenue_counted: number; partner_payout: number; partner_payout_counted: number
  estimate: number; level: number; rate: number
  breakdown?: { category: string; orders: number; revenue: number; unit: string; value: number; priced: boolean; amount: number }[]
}
const client = useQueryClient()
const key = computed(() => ["/api/v1/projects", props.projectId, "billing"])
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Billing }>(`/api/v1/projects/${props.projectId}/billing`) })
const draft = ref<Billing | null>(null)
let original = ""
watch(() => query.data.value?.data, (b) => {
  if (!b) return
  draft.value = JSON.parse(JSON.stringify(b))
  if (!draft.value!.tiers.length) draft.value!.tiers.push({ from: 0, value: 0 })
  draft.value!.category_rates ??= []
  draft.value!.category_field ??= ""
  if (!draft.value!.category_rates.length) draft.value!.category_rates.push({ category: "", unit: "fixed", value: 0 })
  original = JSON.stringify(draft.value)
}, { immediate: true })
const dirty = computed(() => Boolean(draft.value) && JSON.stringify(draft.value) !== original)

const now = new Date()
const months = Array.from({ length: 6 }, (_, i) => {
  const d = new Date(now.getFullYear(), now.getMonth() - i, 1)
  const v = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}`
  return { value: v, label: `Tháng ${String(d.getMonth() + 1).padStart(2, "0")}/${d.getFullYear()}` }
})
const month = ref(months[0]!.value)
const est = useQuery({
  queryKey: computed(() => ["/api/v1/projects", props.projectId, "billing", "estimate", month.value]),
  queryFn: () => api<{ data: { periods: Period[] } }>(`/api/v1/projects/${props.projectId}/billing/estimate?month=${month.value}`),
})

const unitLabel = computed(() => (draft.value?.unit === "percent" ? "% doanh số" : "đ / đơn"))
const fromLabel = computed(() => (draft.value?.basis === "revenue" ? "Doanh số trong kỳ từ (đ)" : "Số đơn trong kỳ từ"))
const kinds = [{ value: "cpl", label: "CPL — tính theo lead" }, { value: "cpa", label: "CPA — tính theo hành động / hồ sơ" }, { value: "cps", label: "CPS — tính theo đơn bán / giải ngân" }]
const units = [{ value: "fixed", label: "Số tiền cố định mỗi đơn" }, { value: "percent", label: "% doanh số (giá trị đơn)" }]
const bases = [{ value: "count", label: "Theo số lượng đơn / lead đạt trong kỳ" }, { value: "revenue", label: "Theo doanh số đạt trong kỳ" }, { value: "category", label: "Theo sản phẩm / gói (mã danh mục đối tác)" }]
const rateUnits = [{ value: "fixed", label: "đ / đơn" }, { value: "percent", label: "% giá trị đơn" }]
const byCategory = computed(() => draft.value?.basis === "category")
const modes = [{ value: "whole", label: "Đạt mốc nào áp mức đó cho cả kỳ" }, { value: "step", label: "Lũy tiến: phần vượt mốc mới tính mức cao" }]
const counts = [{ value: "approved", label: "Chỉ đơn đã duyệt" }, { value: "approved_hold", label: "Đơn đã duyệt + tạm giữ" }]
const periods = [{ value: "month", label: "Hàng tháng" }, { value: "half_month", label: "2 kỳ / tháng (1–15, 16–cuối)" }]
const fmt = (n: number) => new Intl.NumberFormat("vi-VN").format(n)
const day = (d: string) => (d ? d.split("-").reverse().join("/") : "")
const rateText = (p: Period) => (p.rate ? (draft.value?.unit === "percent" ? `${fmt(p.rate)} %` : `${fmt(p.rate)} đ/đơn`) : "Chưa đạt mốc")

const saving = ref(false)
async function save() {
  if (!draft.value) return
  saving.value = true
  try {
    const body = { ...draft.value, category_rates: draft.value.category_rates.filter((c) => c.category.trim()).map((c) => ({ category: c.category.trim(), unit: c.unit, value: Number(c.value) || 0 })), tiers: draft.value.tiers.filter((t) => t.value > 0 || t.from > 0).map((t) => ({ from: Number(t.from) || 0, value: Number(t.value) || 0 })) }
    client.setQueryData(key.value, await api<{ data: Billing }>(`/api/v1/projects/${props.projectId}/billing`, { method: "PUT", body }))
    await client.invalidateQueries({ queryKey: ["/api/v1/projects", props.projectId, "billing", "estimate"] })
    toast({ tone: "success", title: "Đã lưu doanh thu & đối soát" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}

const { locked } = useAdminCatalog() // Admin owns this setting (owner, 2026-12-08): read-only here
</script>
<template>
  <div v-if="draft" class="bil">
    <fieldset :disabled="locked" class="bil__lock">
    <section class="nova-card bil__card">
      <header class="bil__head"><span class="bil__icon"><TrendingUp :size="20" /></span><div><h2>Đối tác trả mình thế nào</h2><p>Bảng mốc phí dịch vụ. Một mốc = một mức cố định; nhiều mốc khi đối tác tăng giá theo số lượng hoặc doanh số.</p></div></header>
      <div class="bil__grid">
        <Field label="Loại tính"><Select v-model="draft.kind" :options="kinds" placeholder="" /></Field>
        <Field v-if="!byCategory" label="Cách trả"><Select v-model="draft.unit" :options="units" placeholder="" /></Field>
        <Field label="Mốc tính theo"><Select v-model="draft.basis" :options="bases" placeholder="" /></Field>
        <Field v-if="!byCategory" label="Áp mốc"><Select v-model="draft.tier_mode" :options="modes" placeholder="" /></Field>
        <Field v-else label="Trường mã danh mục của đối tác"><Input v-model="draft.category_field" placeholder="VD TinVay: product_category" spellcheck="false" /></Field>
        <Field label="Đơn được tính"><Select v-model="draft.count_status" :options="counts" placeholder="" /></Field>
      </div>
      <div v-if="byCategory" class="bil__tiers">
        <div class="bil__tier bil__tier--cat bil__tier--head"><span>Mã sản phẩm / gói (đúng như đối tác gửi)</span><span>Mức nhận</span><span>Đơn vị</span><span /></div>
        <div v-for="(c, i) in draft.category_rates" :key="i" class="bil__tier bil__tier--cat">
          <Input v-model="c.category" placeholder="VD: High" spellcheck="false" />
          <Input v-model.number="c.value" type="number" min="0" step="any" :placeholder="c.unit === 'percent' ? '2' : '300000'" />
          <Select v-model="c.unit" :options="rateUnits" placeholder="" />
          <button type="button" class="bil__x" title="Bỏ mã" :disabled="draft.category_rates.length === 1" @click="draft.category_rates.splice(i, 1)"><Trash2 :size="15" /></button>
        </div>
        <button type="button" class="bil__add" @click="draft.category_rates.push({ category: '', unit: 'fixed', value: 0 })"><Plus :size="14" /> Thêm mã</button>
        <p class="bil__hint">Mỗi mã một mức: cố định mỗi đơn hoặc % giá trị đơn. Đơn mà đối tác không gửi sẵn hoa hồng sẽ được tính theo mức của mã đó. Mã chưa có trong bảng thì không tính.</p>
      </div>
      <div v-else class="bil__tiers">
        <div class="bil__tier bil__tier--head"><span>{{ fromLabel }}</span><span>Mức nhận ({{ unitLabel }})</span><span /></div>
        <div v-for="(t, i) in draft.tiers" :key="i" class="bil__tier">
          <Input v-model.number="t.from" type="number" min="0" :placeholder="i === 0 ? '0' : draft.basis === 'revenue' ? '1000000000' : '100'" />
          <Input v-model.number="t.value" type="number" min="0" step="any" :placeholder="draft.unit === 'percent' ? '1.5' : '150000'" />
          <button type="button" class="bil__x" title="Bỏ mốc" :disabled="draft.tiers.length === 1" @click="draft.tiers.splice(i, 1)"><Trash2 :size="15" /></button>
        </div>
        <button type="button" class="bil__add" @click="draft.tiers.push({ from: 0, value: 0 })"><Plus :size="14" /> Thêm mốc</button>
        <p class="bil__hint">Ví dụ CPL: từ 0 lead → 50.000 đ, từ 100 lead → 60.000 đ, từ 300 lead → 70.000 đ. Ví dụ CPS %: từ 0 đ → 1 %, từ 1 tỷ → 1,5 %.</p>
      </div>
    </section>

    <section class="nova-card bil__card">
      <header class="bil__head"><span class="bil__icon"><CalendarClock :size="20" /></span><div><h2>Đối soát & thanh toán</h2><p>Lịch riêng của dự án này. Ngày được tính sẵn cho từng kỳ ở bảng dưới.</p></div></header>
      <div class="bil__grid">
        <Field label="Kỳ đối soát"><Select v-model="draft.period" :options="periods" placeholder="" /></Field>
        <Field label="Ngày đối soát (tháng sau kỳ)"><Input v-model.number="draft.reconcile_day" type="number" min="1" max="28" /></Field>
        <Field label="Thanh toán sau đối soát (ngày)"><Input v-model.number="draft.payment_days" type="number" min="0" max="120" :disabled="draft.payment_day > 0" /></Field>
        <Field label="Hoặc thanh toán ngày cố định (0 = không)"><Input v-model.number="draft.payment_day" type="number" min="0" max="28" /></Field>
      </div>
      <label class="bil__check"><input v-model="draft.invoice" type="checkbox" /> Đối tác cần hóa đơn VAT trước khi thanh toán</label>
      <Field label="Ghi chú (đầu mối đối soát, file mẫu, điều kiện…)"><Textarea v-model="draft.note" rows="2" maxlength="1000" /></Field>
      <div v-if="!locked" class="bil__save"><Button type="button" :disabled="!dirty || saving" @click="save"><Save :size="15" /> {{ "Lưu" }}</Button></div>
    </section>
    </fieldset>

    <section class="nova-card bil__card">
      <header class="bil__head bil__head--row"><h2>Ước tính theo kỳ</h2><Select v-model="month" :options="months" placeholder="" class="bil__month" /></header>
      <p class="bil__hint">Tính từ đơn đã ghi nhận (postback / đồng bộ API) theo bảng mốc đã lưu. Là số ước tính — số chốt theo biên bản đối soát với đối tác.</p>
      <LoadingState v-if="est.isPending.value" />
      <div v-else class="bil__table">
        <table>
          <thead><tr><th>Kỳ</th><th>Đơn</th><th>Duyệt</th><th>Tạm giữ</th><th>Chờ</th><th>Từ chối</th><th>Tính phí</th><th>{{ draft.basis === "category" ? "Theo mã" : "Mốc đạt" }}</th><th>Ước tính nhận</th><th>Đối tác báo</th><th>Đối soát</th><th>Thanh toán</th></tr></thead>
          <tbody>
            <tr v-for="p in est.data.value?.data.periods ?? []" :key="p.from">
              <td><b>{{ p.label }}</b><small>{{ day(p.from) }} – {{ day(p.to) }}</small></td>
              <td>{{ fmt(p.orders) }}</td><td>{{ fmt(p.approved) }}</td><td>{{ fmt(p.hold) }}</td><td>{{ fmt(p.pending) }}</td><td>{{ fmt(p.rejected) }}</td>
              <td><b>{{ fmt(p.counted) }}</b><small v-if="draft.unit === 'percent' || draft.basis === 'revenue'">{{ formatMinor(p.revenue_counted) }}</small></td>
              <td v-if="draft.basis === 'category'"><span v-for="b in p.breakdown ?? []" :key="b.category" class="bil__cat">{{ b.category || "(trống)" }}: {{ fmt(b.orders) }} đơn → <b v-if="b.priced">{{ formatMinor(b.amount) }}</b><i v-else>chưa có mức</i></span><span v-if="!(p.breakdown ?? []).length">—</span></td>
              <td v-else>{{ rateText(p) }}</td>
              <td class="bil__money">{{ formatMinor(p.estimate) }}</td>
              <td>{{ formatMinor(p.partner_payout_counted) }}<small>tổng mọi trạng thái {{ formatMinor(p.partner_payout) }}</small></td>
              <td>{{ day(p.reconcile) }}</td>
              <td>{{ day(p.pay_by) }}<small v-if="draft.invoice">cần hóa đơn VAT</small></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
  <LoadingState v-else />
</template>
<style scoped>
.bil__lock { display: contents; border: 0; padding: 0; margin: 0; min-width: 0; }
.bil { display: grid; gap: 14px; }
.bil :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.bil__card { display: grid; gap: 12px; }
.bil__head { display: flex; gap: 12px; align-items: flex-start; }
.bil__head--row { justify-content: space-between; align-items: center; }
.bil__head h2 { margin: 0; font-size: 1.05rem; font-weight: 600; color: inherit; }
.bil__head p { margin: 4px 0 0; font-size: .85rem; color: var(--hub-muted, var(--color-body-subtle)); }
.bil__icon { flex: none; display: grid; place-items: center; width: 40px; height: 40px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); }
.bil__grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 12px; }
.bil__tiers { display: grid; gap: 8px; }
.bil__tier { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) 32px; gap: 8px; align-items: center; }
.bil__tier--cat { grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr) 150px 32px; }
.bil__cat { display: block; font-size: .8rem; }
.bil__cat i { color: #b45309; font-style: normal; }
.bil__tier--head { font-size: .8rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.bil__x { display: inline-grid; place-items: center; width: 32px; height: 32px; border: 0; background: transparent; color: #dc2626; cursor: pointer; }
.bil__x:disabled { opacity: .3; cursor: default; }
.bil__add { justify-self: start; display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border: 1px dashed var(--color-border-default); border-radius: 999px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .85rem; cursor: pointer; }
.bil__hint { margin: 0; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.bil__check { display: flex; gap: 8px; align-items: center; font-size: .88rem; cursor: pointer; }
.bil__save { display: flex; justify-content: flex-end; }
.bil__month { width: 180px; }
.bil__table { overflow-x: auto; }
.bil__table table { width: 100%; border-collapse: collapse; font-size: .86rem; }
.bil__table th { padding: 8px 10px; text-align: left; font-size: .74rem; font-weight: 600; text-transform: uppercase; letter-spacing: .03em; color: var(--hub-muted, var(--color-body-subtle)); white-space: nowrap; border-bottom: 1px solid var(--color-border-default); }
.bil__table td { padding: 10px; border-bottom: 1px solid var(--color-border-default); white-space: nowrap; vertical-align: top; }
.bil__table td small { display: block; font-size: .74rem; color: var(--hub-muted, var(--color-body-subtle)); }
.bil__money { font-weight: 700; color: var(--hub-accent, #6d4aff); }
</style>
