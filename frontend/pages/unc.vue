<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Printer } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { day, full, vnMoneyWords } from "~/lib/bi"

// Ủy nhiệm chi, one per person on an approved / paid payment order (Đối soát → Lệnh chi → In UNC), in the common
// Vietnamese layout: paying account (Cài đặt đối soát), beneficiary, amount in figures and in words, content — the
// same content as the Techcombank batch file. Printed or saved as PDF from the browser.
definePageMeta({ layout: "bi", middleware: ["tenant"] })
type Line = { withdrawal_id: string; name: string; code: string; net: number; bank_name: string; bank_account_number: string; bank_account_name: string; open: boolean; withdrawal_status: string }
type Order = { id: string; code: string; status: string; paid_on?: string; created_at: string }
type Company = { name: string; tax_code: string; address: string; bank_name: string; bank_branch: string; account_number: string; account_name: string }
const route = useRoute()
const id = String(route.query.order || "")
const orders = useQuery({ queryKey: ["/api/v1/tenant/finance/orders"], queryFn: () => api<{ data: { orders: Order[] } }>("/api/v1/tenant/finance/orders") })
const lines = useQuery({ queryKey: ["/api/v1/tenant/finance/orders", id, "lines"], queryFn: () => api<{ data: Line[] }>(`/api/v1/tenant/finance/orders/${id}/lines`), enabled: Boolean(id) })
const settings = useQuery({ queryKey: ["/api/v1/tenant/finance/settings"], queryFn: () => api<{ data: { roles: { company: Company } } }>("/api/v1/tenant/finance/settings") })
const order = computed(() => orders.data.value?.data.orders.find((o) => o.id === id))
const company = computed(() => settings.data.value?.data.roles.company)
const items = computed(() => (lines.data.value?.data ?? []).filter((l) => l.open || l.withdrawal_status === "paid"))
const date = computed(() => day(order.value?.paid_on || new Date().toISOString()))
useHead({ title: computed(() => `UNC ${order.value?.code ?? ""}`) })
const printNow = () => window.print()
</script>

<template>
  <div class="unc-wrap">
    <div class="unc-bar">
      <b>Ủy nhiệm chi · {{ order?.code }} · {{ items.length }} phiếu</b>
      <span v-if="company && !company.account_number" class="unc-warn">Chưa nhập tài khoản công ty ở Cài đặt đối soát.</span>
      <button type="button" @click="printNow"><Printer :size="15" /> In / Lưu PDF</button>
    </div>
    <article v-for="(l, i) in items" :key="l.withdrawal_id" class="unc">
      <header>
        <div class="unc-co"><b>{{ company?.name || "…" }}</b><small v-if="company?.tax_code">MST: {{ company.tax_code }}</small></div>
        <div class="unc-title"><h1>ỦY NHIỆM CHI</h1><small>PAYMENT ORDER</small></div>
        <div class="unc-no">Số: <b>{{ order?.code }}/{{ String(i + 1).padStart(3, "0") }}</b><br />Ngày: <b>{{ date }}</b></div>
      </header>
      <table>
        <tbody>
          <tr><th>Tên đơn vị trả tiền</th><td colspan="3"><b>{{ company?.account_name || company?.name }}</b></td></tr>
          <tr><th>Số tài khoản</th><td><b>{{ company?.account_number }}</b></td><th>Tại ngân hàng</th><td>{{ company?.bank_name }}<template v-if="company?.bank_branch"> — {{ company.bank_branch }}</template></td></tr>
          <tr><th>Tên đơn vị nhận tiền</th><td colspan="3"><b>{{ l.bank_account_name }}</b></td></tr>
          <tr><th>Số tài khoản</th><td><b>{{ l.bank_account_number }}</b></td><th>Tại ngân hàng</th><td>{{ l.bank_name }}</td></tr>
          <tr><th>Số tiền bằng số</th><td colspan="3"><b class="unc-amt">{{ full(l.net) }} VND</b></td></tr>
          <tr><th>Số tiền bằng chữ</th><td colspan="3"><i>{{ vnMoneyWords(l.net) }}</i></td></tr>
          <tr><th>Nội dung</th><td colspan="3">{{ order?.code }} CHI HOA HONG {{ (l.code || "").toUpperCase() }}</td></tr>
        </tbody>
      </table>
      <footer>
        <div><b>Đơn vị trả tiền</b><span>Kế toán trưởng</span><span>Chủ tài khoản</span></div>
        <div><b>Ngân hàng</b><span>Giao dịch viên</span><span>Kiểm soát viên</span></div>
      </footer>
    </article>
  </div>
</template>

<style scoped>
.unc-wrap { min-height: 100dvh; background: #EAEAEA; padding: 16px; color: #111; font-family: "Times New Roman", Times, serif; }
.unc-bar { position: sticky; top: 0; z-index: 2; display: flex; align-items: center; gap: 14px; max-width: 800px; margin: 0 auto 14px; padding: 10px 14px; background: #1B1A19; color: #fff; font-family: "Segoe UI", Arial, sans-serif; font-size: 13px; }
.unc-bar button { margin-left: auto; display: inline-flex; align-items: center; gap: 6px; height: 32px; padding: 0 14px; border: 0; border-radius: 2px; background: #118DFF; color: #fff; font: inherit; font-weight: 600; cursor: pointer; }
.unc-warn { color: #FFB900; }
.unc { max-width: 800px; margin: 0 auto 16px; padding: 24px 28px; background: #fff; border: 1px solid #999; break-inside: avoid; page-break-inside: avoid; }
.unc header { display: grid; grid-template-columns: 1fr auto 1fr; align-items: start; gap: 12px; margin-bottom: 14px; }
.unc-co { display: grid; font-size: 13px; }
.unc-title { text-align: center; }
.unc-title h1 { margin: 0; font-size: 22px; letter-spacing: .04em; color: #111 !important; }
.unc-title small { font-size: 11px; letter-spacing: .2em; }
.unc-no { text-align: right; font-size: 13px; line-height: 1.6; }
.unc table { width: 100%; border-collapse: collapse; font-size: 14px; }
.unc th, .unc td { border: 1px solid #555; padding: 7px 9px; text-align: left; vertical-align: top; }
.unc th { width: 22%; font-weight: normal; background: #f4f4f4; color: #111 !important; }
.unc-amt { font-size: 16px; }
.unc footer { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; margin-top: 16px; font-size: 13px; }
.unc footer div { display: grid; grid-template-columns: 1fr 1fr; gap: 4px 10px; text-align: center; }
.unc footer b { grid-column: 1 / -1; }
.unc footer span { padding-bottom: 64px; font-style: italic; }
@media print {
  @page { size: A4; margin: 12mm; }
  .unc-wrap { background: #fff; padding: 0; }
  .unc-bar { display: none; }
  .unc { border: 1px solid #000; margin: 0 0 10mm; max-width: none; }
}
</style>
