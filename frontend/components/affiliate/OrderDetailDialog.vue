<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Building2, CalendarClock, CircleDot, Copy, Link2, History, CircleDollarSign, Coins, HandCoins, Hash, Megaphone, RefreshCw, UserRound } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { formatStamp } from "~/lib/format/date"
import { formatMinor } from "~/lib/format/money"
import { leadFieldText, type LeadField } from "~/lib/affiliate/leadFields"
import { statusLabel } from "~/lib/copy"
import { statusColorHex } from "~/composables/useOrderStatuses"
import { toast } from "~/stores/toast"

// Chi tiết đơn trên máy tính (owner, 2026-10-23: "bấm vào id đó có thể xem thông tin … ở phạm vi cho phép"; then
// "ôm dọc … sao k phải ngang"): a wide card — order id and status on top, the money side by side, then the order
// and the customer in two columns. Only what the orders API already gave this viewer (their scope, masks kept).
const props = defineProps<{ order: Record<string, unknown> | null }>()
const emit = defineEmits<{ close: [] }>()
const names = useNetworkNames()
const orderStatuses = useOrderStatuses()
const { can } = useAccess()
const defs = useQuery({ queryKey: ["/api/v1/tenant/lead-fields"], queryFn: () => api<{ data: { fields: LeadField[] } }>("/api/v1/tenant/lead-fields"), staleTime: 60_000 })
const money = (v: unknown) => formatMinor(Number(v) || 0)
const o = computed(() => props.order ?? {})
const code = computed(() => String(o.value.partner_order_id || o.value.external_order_id || "—"))
const publisherId = computed(() => String(o.value.publisher_id || ""))
const amounts = computed(() => {
  const out = [
    { label: "Giá trị đơn", value: money(o.value.sale_amount), icon: CircleDollarSign, tone: "#2563eb" },
    { label: "Hoa hồng", value: money(o.value.publisher_commission), icon: Coins, tone: "#16a34a" },
  ]
  // Hoa hồng TL / AM (owner, 2026-10-29), when the server gives them to this person.
  if (o.value.tl_commission !== undefined) out.push({ label: "Hoa hồng TL", value: money(o.value.tl_commission), icon: Coins, tone: "#0d9488" })
  if (o.value.am_commission !== undefined) out.push({ label: "Hoa hồng AM", value: money(o.value.am_commission), icon: Coins, tone: "#d97706" })
  if (o.value.advertiser_payout !== undefined && can("settings.manage")) out.push({ label: "Chi trả Advertiser", value: money(o.value.advertiser_payout), icon: HandCoins, tone: "#7c3aed" })
  return out
})
const orderRows = computed(() => [
  { label: "conversion_id", value: String(o.value.partner_conversion_id || o.value.id || "—"), icon: Hash, mono: true },
  { label: "Chiến dịch", value: names.campaign(o.value.campaign_id) || "—", icon: Megaphone },
  { label: "Advertiser", value: names.advertiserForProject(o.value.project_id) || "—", icon: Megaphone },
  { label: "Ngày phát sinh", value: formatStamp(o.value.created_at) || "—", icon: CalendarClock },
  { label: "Ngày cập nhật", value: o.value.updated_at ? formatStamp(o.value.updated_at) : "—", icon: RefreshCw },
])
// Lịch sử trạng thái: HUB's own log (every change, with its time) and the partner's dated steps (FE Credit).
type Step = { at: string; source: "hub" | "partner"; status?: string; biz_status?: string; partner_status?: string; seeded?: boolean }
const orderId = computed(() => String(props.order?.id || ""))
const history = useQuery({ queryKey: computed(() => ["/api/v1/conversions/history", orderId.value]), enabled: computed(() => Boolean(orderId.value)), queryFn: () => api<{ data: Step[] }>(`/api/v1/conversions/${orderId.value}/history`) })
const steps = computed(() => history.data.value?.data ?? [])
const stepLabel = (st: Step) => orderStatuses.label(st.biz_status) || (st.status ? statusLabel(st.status) : "")
const baseTone: Record<string, string> = { pending: "#2563eb", hold: "#0d9488", approved: "#16a34a", paid: "#16a34a", rejected: "#dc2626", cancelled: "#6b7280" }
const stepColor = (st: Step) => statusColorHex[orderStatuses.color(st.biz_status)] || baseTone[st.status ?? ""] || "#8a94a6"
const deeplink = computed(() => String(o.value.deeplink || ""))
async function copyDeeplink() {
  try {
    await navigator.clipboard.writeText(deeplink.value)
    toast({ tone: "success", title: "Đã sao chép deeplink" })
  } catch {
    toast({ tone: "error", title: "Không sao chép được" })
  }
}
// Who made each step (owner, 2026-10-24): the customer's own moves in the app (download, registration, login, loan
// onboarding, eSign, drop-off) or the partner's answer (eligibility, offer, disbursement, reject, cancel, referral code).
const actionOf = (st: Step) => String(st.partner_status ?? "").split(" · ").filter(Boolean).pop() ?? ""
const customerMove = /download|registration|register|login|onboarding|e-?sign|drop.?off|đăng ký|tải app/i
const actorOf = (st: Step): "customer" | "partner" => (customerMove.test(actionOf(st)) ? "customer" : "partner")
const customerRows = computed(() => {
  const fields = (o.value.fields as Record<string, string> | undefined) ?? {}
  return (defs.data.value?.data.fields ?? []).filter((f) => fields[f.key]).map((f) => ({ label: f.label, value: leadFieldText(f.kind, fields[f.key]) }))
})
</script>
<template>
  <FormDialog :open="Boolean(order)" size="lg" title="Chi tiết đơn" :description="names.campaign(o.campaign_id)" @update:open="(v) => { if (!v) emit('close') }">
    <div v-if="order" class="od">
      <div class="od__main">
      <header class="od__top">
        <div class="od__id"><small>Mã đơn (Trans_id)</small><b>{{ code }}</b></div>
      </header>

      <div class="od__money" :style="{ '--n': amounts.length }">
        <div v-for="a in amounts" :key="a.label" class="od__amt" :style="{ '--tone': a.tone }">
          <span class="od__amt-ico"><component :is="a.icon" :size="18" /></span>
          <div><small>{{ a.label }}</small><b>{{ a.value }}</b></div>
        </div>
      </div>

      <div class="od__cols">
        <section>
          <h3>Đơn hàng</h3>
          <dl>
            <dt><component :is="CircleDot" :size="14" />Trạng thái</dt>
            <dd><component :is="orderStatuses.badge(o)" /></dd>
            <dt><UserRound :size="14" />Publisher</dt>
            <dd>
              <NuxtLink v-if="publisherId && can('publishers.read')" :to="`/user_manager/members/${publisherId}`" class="od__link">{{ names.publisher(o.publisher_id) || "—" }}</NuxtLink>
              <template v-else>{{ publisherId ? names.publisher(o.publisher_id) || "—" : "Chưa gán" }}</template>
            </dd>
            <template v-for="r in orderRows" :key="r.label">
              <dt><component :is="r.icon" :size="14" />{{ r.label }}</dt>
              <dd :class="{ 'od__mono': r.mono }">{{ r.value }}</dd>
            </template>
            <template v-if="deeplink">
              <dt><Link2 :size="14" />Deeplink</dt>
              <dd><button type="button" class="od__copy" @click="copyDeeplink"><Copy :size="13" />Sao chép</button></dd>
            </template>
          </dl>
        </section>
        <section>
          <h3>Khách hàng</h3>
          <dl v-if="customerRows.length">
            <template v-for="r in customerRows" :key="r.label"><dt>{{ r.label }}</dt><dd>{{ r.value }}</dd></template>
          </dl>
          <p v-else class="od__none">Đơn này không có thông tin khách.</p>
        </section>
      </div>

      </div>
      <aside class="od__hist">
        <h3><History :size="14" /> Lịch sử trạng thái</h3>
        <ol v-if="steps.length">
          <li v-for="(st, i) in steps" :key="i" :class="`od__step od__step--${actorOf(st)}`">
            <span class="od__who-ico"><component :is="actorOf(st) === 'customer' ? UserRound : Building2" :size="15" /></span>
            <div class="od__step-body">
              <div class="od__step-top"><b>{{ actorOf(st) === "customer" ? "Khách hàng" : "Đối tác" }}</b><time>{{ formatStamp(st.at) }}</time></div>
              <p v-if="actionOf(st)" class="od__action">{{ actionOf(st) }}</p>
              <span v-if="stepLabel(st)" class="od__chip" :style="{ '--tone': stepColor(st) }">{{ stepLabel(st) }}</span>
              <small v-if="st.seeded">Trạng thái lúc HUB bắt đầu ghi lịch sử</small>
            </div>
          </li>
        </ol>
        <p v-else class="od__none">Chưa có lịch sử.</p>
      </aside>
    </div>
  </FormDialog>
</template>
<style scoped>
.od { display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 16px; align-items: stretch; }
.od__main { display: grid; gap: 16px; align-content: start; min-width: 0; }
.od__top { display: flex; flex-wrap: wrap; align-items: center; gap: 12px 18px; }
.od__id { display: grid; gap: 2px; margin-right: 4px; }
.od__id small, .od__amt small { font-size: .74rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.od__id b { font-size: 1.15rem; font-weight: 800; letter-spacing: .01em; overflow-wrap: anywhere; }
.od__copy { display: inline-flex; align-items: center; gap: 5px; height: 26px; padding: 0 10px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .8rem; font-weight: 700; cursor: pointer; }
.od__copy:hover { border-color: var(--hub-accent, #6d4aff); color: var(--hub-accent, #6d4aff); }
.od__link { font-weight: 700; color: var(--hub-accent, #6d4aff); text-decoration: none; }
.od__link:hover { text-decoration: underline; text-underline-offset: 3px; }
.od__money { display: grid; grid-template-columns: repeat(var(--n), minmax(0, 1fr)); gap: 10px; }
.od__amt { display: flex; align-items: center; gap: 12px; padding: 14px 16px; border-radius: 14px; border: 1px solid var(--hub-line, var(--color-border-default)); background: color-mix(in srgb, var(--tone) 6%, transparent); }
.od__amt-ico { display: grid; place-items: center; width: 38px; height: 38px; border-radius: 11px; background: color-mix(in srgb, var(--tone) 16%, transparent); color: var(--tone); flex: none; }
.od__amt div { display: grid; gap: 2px; min-width: 0; }
.od__amt b { font-size: 1.12rem; font-weight: 800; white-space: nowrap; }
.od__cols { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.od__cols section { padding: 14px 16px; border-radius: 14px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.od__cols h3 { margin: 0 0 10px; font-size: .78rem; font-weight: 800; letter-spacing: .06em; text-transform: uppercase; color: var(--hub-muted, var(--color-body-subtle)); }
.od__cols dl { display: grid; grid-template-columns: auto 1fr; gap: 9px 14px; margin: 0; font-size: .88rem; }
.od__cols dt { display: inline-flex; align-items: center; gap: 6px; color: var(--hub-muted, var(--color-body-subtle)); white-space: nowrap; }
.od__cols dd { margin: 0; font-weight: 600; text-align: right; overflow-wrap: anywhere; }
.od__mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .82rem; }
.od__none { margin: 0; font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
/* The history column is as tall as the details beside it and scrolls inside, so the card stays wide. */
.od__hist { position: relative; display: flex; flex-direction: column; min-height: 0; padding: 14px 16px; border-radius: 14px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.od__hist h3 { display: flex; align-items: center; gap: 6px; margin: 0 0 12px; font-size: .78rem; font-weight: 800; letter-spacing: .06em; text-transform: uppercase; color: var(--hub-muted, var(--color-body-subtle)); }
.od__hist ol { position: absolute; inset: 44px 8px 12px 16px; display: grid; align-content: start; gap: 0; margin: 0; padding: 0 8px 0 0; list-style: none; overflow-y: auto; }
.od__step { --actor: #7c3aed; position: relative; display: grid; grid-template-columns: 30px minmax(0, 1fr); gap: 10px; padding-bottom: 14px; font-size: .84rem; }
.od__step--customer { --actor: #0284c7; }
.od__step::after { content: ""; position: absolute; left: 14px; top: 32px; bottom: 2px; width: 2px; border-radius: 2px; background: var(--hub-line, var(--color-border-default)); }
.od__step:last-child::after { display: none; }
.od__who-ico { display: grid; place-items: center; width: 30px; height: 30px; border-radius: 50%; color: var(--actor); background: color-mix(in srgb, var(--actor) 14%, transparent); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--actor) 30%, transparent); }
.od__step-body { display: grid; gap: 3px; min-width: 0; padding-top: 1px; }
.od__step-top { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
.od__step-top b { font-size: .8rem; font-weight: 800; color: var(--actor); }
.od__step-top time { font-size: .74rem; }
.od__action { margin: 0; font-weight: 600; overflow-wrap: anywhere; }
.od__chip { justify-self: start; padding: 1px 9px; border-radius: 999px; font-size: .74rem; font-weight: 700; color: var(--tone); background: color-mix(in srgb, var(--tone) 13%, transparent); }
.od__hist time { color: var(--hub-muted, var(--color-body-subtle)); white-space: nowrap; }
.od__hist small { font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); }
@media (max-width: 900px) {
  .od { grid-template-columns: 1fr; }
  .od__hist ol { position: static; max-height: 280px; }
}
@media (max-width: 720px) {
  .od__money, .od__cols { grid-template-columns: 1fr; }
}
</style>
<style>
/* A wider card for the order detail (owner: "hộp ngang"). */
html.hub-astra .nova-modal__panel:has(.od) { width: min(calc(100vw - 2rem), 76rem) !important; max-width: min(calc(100vw - 2rem), 76rem) !important; }
</style>
