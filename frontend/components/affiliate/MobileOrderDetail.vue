<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { ChevronLeft, ChevronRight, Copy, History } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { statusLabel } from "~/lib/affiliate/present"
import { artColors, longStamp, shortStamp, statusTone, tileColors, tileText, vnd } from "~/lib/aurora"
import { toast } from "~/stores/toast"

// Chi tiết đơn hàng and Lịch sử xử lý on a phone, "VIP Aurora" (owner, 2026-10-24, canvas: H_OrderDetail +
// H_OrderHistory): a full screen over the list — the campaign's colour card with status, update time, value and
// commission; every fact of the order with Sao chép deeplink; then the history, step by step, each a customer's move
// (Khách hàng) or the partner's answer (Đối tác). Only what the orders API gave this viewer (scope, masks kept).
const props = defineProps<{ order: Record<string, unknown> | null }>()
const emit = defineEmits<{ close: [] }>()
const names = useNetworkNames()
const statuses = useOrderStatuses()
const { can } = useAccess()
const view = ref<"detail" | "history">("detail")
watch(() => props.order, () => (view.value = "detail"))
const o = computed(() => props.order ?? {})
const base = (s: unknown) => (s === "paid" ? "approved" : String(s ?? ""))
const campaign = computed(() => names.campaign(o.value.campaign_id) || String(o.value.campaign_name || "Đơn hàng"))
const label = computed(() => statuses.label(o.value.biz_status) || statusLabel(base(o.value.status)))
const tone = computed(() => statusTone(statuses.color(o.value.biz_status) || undefined, base(o.value.status)))
const code = computed(() => String(o.value.partner_order_id || o.value.external_order_id || o.value.id || ""))
const deeplink = computed(() => String(o.value.deeplink || ""))
const fields = computed(() => (o.value.fields as Record<string, string> | undefined) ?? {})
const rows = computed(() => {
  const out: [string, string][] = [["Chiến dịch", campaign.value], ["Mã đơn (Trans_id)", code.value]]
  if (can("publishers.read") && o.value.publisher_id) out.push(["Publisher", names.publisher(o.value.publisher_id) || "—"])
  out.push(["Giá trị đơn", vnd(o.value.sale_amount)], ["Hoa hồng", vnd(o.value.publisher_commission)])
  if (o.value.tl_commission !== undefined) out.push(["Hoa hồng TL", vnd(o.value.tl_commission)])
  if (o.value.am_commission !== undefined) out.push(["Hoa hồng AM", vnd(o.value.am_commission)])
  out.push(["conversion_id", String(o.value.partner_conversion_id || o.value.id || "—")])
  if (fields.value.product) out.push(["Sản phẩm", fields.value.product])
  out.push(["Ngày phát sinh", longStamp(o.value.created_at)], ["Ngày cập nhật", longStamp(o.value.updated_at)])
  if (o.value.approved_on) out.push(["Ngày duyệt / GN", longStamp(o.value.approved_on)])
  const customer = [fields.value.customer_name, fields.value.customer_phone].filter(Boolean).join(" · ")
  if (customer) out.push(["Khách hàng", customer])
  return out
})

type Step = { at: string; status?: string; biz_status?: string; partner_status?: string }
const id = computed(() => String(props.order?.id || ""))
const history = useQuery({ queryKey: computed(() => ["/api/v1/conversions/history", id.value]), enabled: computed(() => Boolean(id.value)), queryFn: () => api<{ data: Step[] }>(`/api/v1/conversions/${id.value}/history`) })
const customerMove = /download|registration|register|login|onboarding|e-?sign|drop.?off|đăng ký|tải app/i
const steps = computed(() => (history.data.value?.data ?? []).map((st) => {
  const text = String(st.partner_status ?? "").split(" · ").filter(Boolean).pop() ?? ""
  const b = base(st.status)
  return { at: st.at, text: text || (statuses.label(st.biz_status) || statusLabel(b)), customer: customerMove.test(text), label: statuses.label(st.biz_status) || (st.status ? statusLabel(b) : ""), tone: statusTone(statuses.color(st.biz_status) || undefined, b) }
}))

async function copyDeeplink() {
  try {
    await navigator.clipboard.writeText(deeplink.value)
    toast({ tone: "success", title: "Đã sao chép deeplink" })
  } catch {
    toast({ tone: "error", title: "Không sao chép được" })
  }
}
function back() {
  if (view.value === "history") view.value = "detail"
  else emit("close")
}
</script>

<template>
  <Teleport to="body">
    <Transition name="au-page">
    <div v-if="order" class="au mod" role="dialog" aria-modal="true" :aria-label="view === 'detail' ? 'Chi tiết đơn hàng' : 'Lịch sử xử lý'">
      <div class="au-glow" style="height: 300px" />
      <header class="au-head">
        <button type="button" class="au-round" aria-label="Quay lại" @click="back"><ChevronLeft :size="22" :stroke-width="2.2" /></button>
        <div class="au-head__text"><h1>{{ view === "detail" ? "Chi tiết đơn hàng" : "Lịch sử xử lý" }}</h1><span v-if="view === 'history'" class="au-head__sub">{{ code }}</span></div>
      </header>

      <div v-if="view === 'detail'" class="au-body">
        <section class="au-art mod__hero" :style="artColors(campaign)">
          <div class="mod__heroin">
            <div class="mod__heroid"><span class="au-ini" :style="tileColors(campaign)">{{ tileText(campaign) }}</span><div><b>{{ campaign }}</b><small>{{ code }}</small></div></div>
            <div class="mod__herost"><span class="au-st" :style="{ '--tone': tone }">{{ label }}</span><small>Cập nhật {{ shortStamp(o.updated_at || o.created_at) }}</small></div>
            <div class="mod__heromoney"><div><small>Giá trị đơn</small><b class="au-num">{{ vnd(o.sale_amount) }}</b></div><div><small>Hoa hồng</small><b class="au-num">{{ vnd(o.publisher_commission) }}</b></div></div>
          </div>
        </section>
        <section class="au-card">
          <div v-for="[k, v] in rows" :key="k" class="au-kv"><span>{{ k }}</span><span>{{ v }}</span></div>
          <div class="au-kv"><span>Trạng thái</span><span><span class="au-st" :style="{ '--tone': tone }">{{ label }}</span></span></div>
          <div v-if="deeplink" class="mod__deep"><span>Deeplink</span><span class="mod__deeplink">{{ deeplink.replace(/^https?:\/\//, "") }}</span><button type="button" class="au-round mod__copy" aria-label="Sao chép deeplink" @click="copyDeeplink"><Copy :size="18" /></button></div>
        </section>
        <button type="button" class="au-glass mod__histlink" @click="view = 'history'">
          <span class="au-ico"><History :size="20" /></span><b>Lịch sử xử lý</b><span class="au-muted">{{ steps.length }} bước</span><ChevronRight :size="18" class="au-muted" />
        </button>
      </div>

      <div v-else class="au-body">
        <ol v-if="steps.length" class="au-tl">
          <li v-for="(st, i) in steps" :key="i">
            <div class="au-tl__rail"><span class="au-tl__dot"><i /></span><span class="au-tl__line" /></div>
            <div class="au-tl__card">
              <div style="display: flex; align-items: center"><span class="au-st" :class="st.customer ? 'au-st--customer' : 'au-st--partner'">{{ st.customer ? "Khách hàng" : "Đối tác" }}</span><time>{{ shortStamp(st.at) }}</time></div>
              <b>{{ st.text }}</b>
              <div v-if="st.label"><span class="au-st" :style="{ '--tone': st.tone }">{{ st.label }}</span></div>
            </div>
          </li>
        </ol>
        <p v-else-if="history.data.value" class="au-empty">Chưa có lịch sử.</p>
      </div>
    </div>
    </Transition>
  </Teleport>
</template>

<style>
.mod { position: fixed; inset: 0; z-index: 65; overflow-y: auto; padding-bottom: 30px; }
.mod__hero { border-radius: 22px; border: 1px solid rgba(255, 255, 255, .2); }
.mod__heroin { position: relative; z-index: 1; display: grid; gap: 12px; padding: 14px; background: linear-gradient(180deg, rgba(7, 6, 15, .1), rgba(7, 6, 15, .55)); }
.mod__heroid { display: flex; align-items: center; gap: 12px; }
.mod__heroid .au-ini { width: 46px; height: 46px; border-radius: 15px; font-size: 15px; }
.mod__heroid > div { display: grid; flex: 1; min-width: 0; }
.mod__heroid b { font-size: 16px; font-weight: 600; }
.mod__heroid small { font-size: 12px; opacity: .92; overflow-wrap: anywhere; }
.mod__herost { display: flex; align-items: center; gap: 8px; }
.mod__herost small { margin-left: auto; font-size: 12px; opacity: .92; }
.mod__heromoney { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.mod__heromoney > div { display: grid; padding: 8px 10px; border-radius: 12px; background: rgba(7, 6, 15, .45); min-width: 0; }
.mod__heromoney small { font-size: 12px; opacity: .85; }
.mod__heromoney b { font-size: 17px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mod__deep { display: flex; align-items: center; gap: 8px; padding: 8px 0 0; }
.mod__deep > span:first-child { flex: none; width: 116px; color: var(--au-muted); font-size: 13px; }
.mod__deeplink { flex: 1; min-width: 0; text-align: right; font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mod__copy { border-radius: 12px; }
.mod__histlink { display: flex; align-items: center; gap: 12px; min-height: 60px; padding: 0 14px; border-radius: 20px; color: var(--au-text); font: inherit; text-align: left; cursor: pointer; width: 100%; }
.mod__histlink b { flex: 1; font-weight: 500; }
.mod__histlink .au-muted { font-size: 13px; }
</style>
