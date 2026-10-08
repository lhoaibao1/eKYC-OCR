<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowRight, Save, Settings2, Sparkles } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import type { LeadField } from "~/lib/affiliate/leadFields"

// Macro đối tác → trường báo cáo (admin, campaign page). The partner's postback parameter names differ per
// campaign; mapping them here lets the orders report show every campaign's leads under the same columns.
const props = defineProps<{ campaignId: string }>()
type Data = { map: Record<string, string>; fields: LeadField[]; seen: string[]; configured: string[]; samples: Record<string, string>[]; partner_label?: string; catalog?: string[] | null }
const client = useQueryClient()
const key = computed(() => ["/api/v1/campaigns", props.campaignId, "field-map"])
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Data }>(`/api/v1/campaigns/${props.campaignId}/field-map`) })
const draft = ref<Record<string, string>>({})
watch(() => query.data.value?.data.map, (m) => { if (m) draft.value = { ...m } }, { immediate: true })
const fields = computed(() => query.data.value?.data.fields ?? [])
const seen = computed(() => query.data.value?.data.seen ?? [])
const available = computed(() => [...new Set([...seen.value, ...(query.data.value?.data.configured ?? [])])].sort())
const samples = computed(() => query.data.value?.data.samples ?? [])
function source(f: LeadField) { return (draft.value[f.key] || '').trim().replace(/^\{|\}$/g, '') || f.key }
function example(f: LeadField) { return samples.value.map((r) => r[source(f)]).find(Boolean) || '—' }
const used = computed(() => new Set(Object.values(draft.value).filter(Boolean)))
const dirty = computed(() => {
  const saved = query.data.value?.data.map ?? {}
  const keys = new Set([...Object.keys(saved), ...Object.keys(draft.value)])
  return [...keys].some((k) => (saved[k] ?? "") !== (draft.value[k] ?? "").trim())
})
const mapped = computed(() => fields.value.filter((f) => (draft.value[f.key] ?? "").trim()).length)
// Choices for each row (owner, 2026-10-01: pick from lists, no typing): what arrived, the partner's documented
// macros, and what the postback is set to send. "Nhập tay" stays for anything else.
const catalog = computed(() => query.data.value?.data.catalog ?? [])
const sampleOf = (name: string) => samples.value.map((r) => r[name]).find(Boolean) || ""
const groups = computed(() => {
  const got = new Set(seen.value)
  const conf = (query.data.value?.data.configured ?? []).filter((n) => !got.has(n))
  const cat = catalog.value.filter((n) => !got.has(n) && !conf.includes(n))
  return [
    { label: "Đã nhận từ đối tác", items: seen.value },
    { label: "Đã cấu hình trong Postback", items: conf },
    { label: `Macro của ${query.data.value?.data.partner_label || "đối tác"}`, items: cat },
  ].filter((g) => g.items.length)
})
const known = computed(() => new Set(groups.value.flatMap((g) => g.items)))
// One searchable list: field name, an example value and where it comes from. Typing a name not in the list is allowed.
const choices = computed(() => groups.value.flatMap((g) => g.items.map((m) => ({ value: m, label: m, hint: [sampleOf(m), g.label].filter(Boolean).join(" · ") }))))
// Usual partner names for each standard field; the first one actually available is suggested.
const aliases: Record<string, string[]> = {
  customer_name: ["fullname", "full_name", "customer_name", "cus_name", "name", "ho_ten"],
  customer_phone: ["phone", "phone_number", "customer_phone", "sdt", "mobile", "msisdn"],
  customer_email: ["email", "customer_email"],
  id_number: ["cccd", "id_number", "national_id", "cmnd"],
  province: ["province", "geo_city", "city", "geo_region", "region", "tinh"],
  product: ["product_name", "offer_name", "product_category", "product", "goal_id"],
  amount: ["transaction_value", "sale_amount", "conversion_sale_amount", "sale_value", "amount", "product_price"],
  partner_status: ["conversion_status", "conv_status", "status"],
  reason: ["reason_rejected", "status_message", "reason"],
  sub_id: ["sub1", "aff_sub1", "sub_id1", "sub_id"],
  lead_time: ["transaction_time", "conversion_time", "sales_time", "click_time", "postback_time"],
}
function suggest() {
  let n = 0
  for (const f of fields.value) {
    if ((draft.value[f.key] ?? "").trim()) continue
    const hit = (aliases[f.key] ?? [f.key]).find((a) => known.value.has(a))
    if (hit) { draft.value[f.key] = hit; n++ }
  }
  toast({ tone: n ? "success" : "info", title: n ? `Đã gợi ý ${n} cột — kiểm tra rồi bấm Lưu` : "Không tìm thêm được cột nào để gợi ý" })
}
const saving = ref(false)
async function save() {
  saving.value = true
  try {
    client.setQueryData(key.value, await api<{ data: Data }>(`/api/v1/campaigns/${props.campaignId}/field-map`, { method: "PUT", body: { map: draft.value } }))
    await client.invalidateQueries({ queryKey: ["/api/v1/conversions"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/leads"] })
    toast({ tone: "success", title: "Đã lưu map cột báo cáo" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <section class="offer-box mmc">
    <header class="mmc__head">
      <div>
        <h2>Trường đối tác → cột báo cáo</h2>
        <p class="offer-muted">Chọn tên tham số nhận từ postback hoặc trường trả trong API, rồi gán vào cột cần hiển thị. Ví dụ: <code>fullname</code> → Tên khách hàng, <code>phone</code> → Số điện thoại. Lưu xong áp dụng cả đơn đã nhận.</p>
      </div>
      <span class="mmc__count">{{ mapped }}/{{ fields.length }} đã gán</span>
    </header>
    <LoadingState v-if="query.isPending.value" />
    <ErrorState body="Tải lại trang để thử lại." v-else-if="query.isError.value" :title="errorMessage(query.error.value, 'Không tải được map trường')" />
    <template v-else>
      <div v-if="seen.length" class="mmc__seen"><small>Trường đã nhận từ API / postback:</small><code v-for="m in seen" :key="m" :class="{ used: used.has(m) }">{{ m }}</code></div>
      <p v-else class="mmc__seen offer-muted"><small>Chưa có dữ liệu nhận được. Có thể nhập tên tham số theo tài liệu hoặc chọn tham số đã cấu hình trong Postback.</small></p>
      <div class="mmc__tools"><button type="button" class="mmc__suggest" @click="suggest"><Sparkles :size="14" /> Tự gợi ý theo tên trường</button></div>
      <div class="mmc__labels"><span>Trường nguồn của đối tác</span><span /><span>Cột hiển thị trong Lead / Đơn hàng</span><span>Giá trị mẫu (đã che)</span></div>
      <div class="mmc__grid">
        <div v-for="f in fields" :key="f.key" class="mmc__row">
          <div class="mmc__source"><small>Trường nguồn</small>
            <Combobox :model-value="draft[f.key] || ''" :options="choices" allow-custom clearable :placeholder="`Tự nhận theo mã ${f.key}`" @update:model-value="draft[f.key] = String($event || '')" />
          </div>
          <ArrowRight :size="15" class="mmc__arrow" />
          <span class="mmc__field">{{ f.label }}<small>{{ f.key }}</small></span>
          <span class="mmc__sample">{{ example(f) }}<small v-if="samples.length && !samples.some((r) => source(f) in r)">Chưa có giá trị trong mẫu</small></span>
        </div>
      </div>
      <p class="offer-muted">Tên nguồn là tên tham số trong link postback, không phải macro nằm trong ngoặc. Ví dụ link có <code>phone={customer_phone}</code> thì nguồn là <code>phone</code>. API lồng nhau dùng <code>customer.phone</code>. Để trống: tự nhận theo mã cột.</p>
      <footer class="mmc__foot">
        <NuxtLink to="/setting/report-fields" class="mmc__link"><Settings2 :size="14" /> Thêm / sửa cột báo cáo</NuxtLink>
        <Button type="button" :disabled="!dirty || saving" @click="save"><Save :size="15" /> {{ saving ? 'Đang lưu…' : 'Lưu map cột' }}</Button>
      </footer>
      <p class="offer-muted">Cột có dữ liệu sẽ hiện trong Lead / Đơn hàng. Nếu đã tùy chọn cột trước đó, mở “Cột” để bật cột vừa gán.</p>
    </template>
  </section>
</template>
<style scoped>
.mmc { display: grid; gap: 14px; }
.mmc :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.mmc__head { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; }
.mmc__head h2 { margin: 0 0 6px; font-size: 1.25rem; font-weight: 600; color: inherit; }
.mmc__head p { margin: 0; font-size: .88rem; }
.mmc code { padding: 1px 6px; border-radius: 6px; background: color-mix(in srgb, currentColor 7%, transparent); font-size: .82rem; }
.mmc__count { flex: none; padding: 4px 10px; border-radius: 999px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); font-size: .8rem; font-weight: 600; white-space: nowrap; }
.mmc__seen { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin: 0; }
.mmc__seen small { color: var(--of-muted, #6b7280); }
.mmc__seen code.used { background: color-mix(in srgb, #16a34a 14%, transparent); color: #15803d; }
.mmc__tools { display: flex; justify-content: flex-end; }
.mmc__suggest { display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .85rem; cursor: pointer; }
.mmc__grid { display: grid; gap: 8px; }
.mmc__labels { display: grid; grid-template-columns: minmax(0,1fr) 16px minmax(0,1fr) minmax(0,.8fr); gap: 12px; font-size: .8rem; color: var(--hub-muted); }
.mmc__source { display: grid; min-width: 0; }
.mmc__source > small { display: none; }
.mmc__sample { font-size: .85rem; overflow-wrap: anywhere; }
.mmc__sample small { display: block; color: var(--hub-muted); }
.mmc__row { display: grid; grid-template-columns: minmax(0,1fr) 16px minmax(0,1fr) minmax(0,.8fr); align-items: center; gap: 8px; padding: 6px 0; border-bottom: 1px dashed var(--of-line, #e5e7eb); }
.mmc__field { display: grid; font-size: .9rem; font-weight: 500; }
.mmc__field small { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .74rem; font-weight: 400; color: var(--of-muted, #6b7280); }
.mmc__arrow { color: var(--of-muted, #9ca3af); }
.mmc__input { width: 100%; height: 34px; padding: 0 10px; border: 1px solid var(--color-border-default, #e5e7eb); border-radius: 8px; background: transparent; color: inherit; font: inherit; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .84rem; }
.mmc__input::placeholder { font-family: inherit; font-size: .76rem; opacity: .55; }
.mmc__input:focus { outline: 2px solid color-mix(in srgb, var(--hub-accent, #6d4aff) 40%, transparent); outline-offset: 0; border-color: var(--hub-accent, #6d4aff); }
.mmc__foot { display: flex; justify-content: space-between; align-items: center; gap: 10px; }
.mmc__link { display: inline-flex; align-items: center; gap: 6px; color: var(--hub-accent, #6d4aff); font-size: .86rem; text-decoration: none; }
@media (max-width: 760px) { .mmc__grid { grid-template-columns: minmax(0, 1fr); } }
</style>

<style scoped>
@media(max-width: 640px) {
  .mmc__labels { display:none; }
  .mmc__row { grid-template-columns: minmax(0,1fr) 16px minmax(0,1fr); }
  .mmc__sample { grid-column: 1 / -1; }
  .mmc__source > small { display:block; color: var(--hub-muted); }
}
</style>
