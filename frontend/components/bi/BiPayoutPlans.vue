<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import BiSelect from "./BiSelect.vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Lịch chi hoa hồng (owner, 2026-10-31: "những chiến dịch sẽ chi theo tuần bao nhiêu % … 1 tuần trả 3% và T+1 sẽ trả
// 0.7% còn lại"; T+1 = after the monthly reconciliation). Each person's own rate stays in the HUB (Khoán hoa hồng, AM
// → TeamLead → member); here a project only says when it is paid. Backend payout_plan_setting.go.
type Plan = { first_bps: number; first?: string; rest?: string; rest_day?: number } | null
type Row = { project_id: string; project: string; partner: string; campaigns: string[]; source: "doisoat" | "config" | "none"; plan: Plan }
const client = useQueryClient()
const q = useQuery({ queryKey: ["/api/v1/tenant/finance/payout-plans"], queryFn: () => api<{ data: { projects: Row[]; can_edit: boolean } }>("/api/v1/tenant/finance/payout-plans") })
const rows = computed(() => q.data.value?.data.projects ?? [])
const canEdit = computed(() => q.data.value?.data.can_edit === true)
const editing = ref("")
const form = reactive({ mode: "once", pct: "3", rest: "statement", rest_day: "20" })
function describe(p: Plan) {
  if (!p || p.first_bps <= 0) return "Chi một lần khi đối tác trả tiền kỳ"
  const pct = (p.first_bps / 100).toLocaleString("vi-VN")
  return `Tuần: tối đa ${pct}% giá trị đơn · Phần còn lại: ${p.rest === "statement" ? "sau khi chốt đối soát tháng (T+1)" : `ngày ${p.rest_day || 20} tháng sau`}`
}
function edit(r: Row) {
  editing.value = r.project_id
  Object.assign(form, { mode: r.plan && r.plan.first_bps > 0 ? "split" : "once", pct: String((r.plan?.first_bps ?? 300) / 100), rest: r.plan?.rest === "statement" || !r.plan ? "statement" : "day", rest_day: String(r.plan?.rest_day || 20) })
}
const busy = ref(false)
async function save(r: Row) {
  const pct = Number(form.pct.replace(",", "."))
  if (form.mode === "split" && !(pct > 0 && pct <= 100)) return toast({ tone: "error", title: "% chi tuần từ 0 đến 100" })
  if (!(await askConfirm({ kind: "money", title: `Đổi lịch chi của ${r.project}?`, body: "Hoa hồng chưa chi của dự án được tính lại hạn chi ngay; khoản đã chi giữ nguyên.", ok: "Lưu lịch chi" }))) return
  busy.value = true
  try {
    const body = form.mode === "split" ? { first_bps: Math.round(pct * 100), rest: form.rest === "statement" ? "statement" : "", rest_day: Number(form.rest_day) } : { first_bps: 0 }
    await api(`/api/v1/tenant/finance/payout-plans/${r.project_id}`, { method: "PUT", body })
    editing.value = ""
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/finance/payout-plans"] })
    toast({ tone: "success", title: `Đã lưu lịch chi ${r.project}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được lịch chi") })
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="bi-page">
    <section class="v v-full">
      <header class="v-h"><div><h4>Lịch chi hoa hồng</h4><p class="bi-muted">% của từng người (AM → TeamLead → thành viên) đặt ở HUB, mục Khoán hoa hồng. Ở đây chọn mỗi dự án chi khi nào: phần chi tuần tối đa bao nhiêu % giá trị đơn, phần còn lại của mỗi người chi sau khi chốt đối soát tháng. Đến hạn, HUB tự đưa vào kỳ chi.</p></div></header>
      <p v-if="q.isError.value" class="bi-notice is-error" role="alert">{{ (q.error.value as Error).message }}</p>
      <div class="v-scroll">
        <table class="v-table">
          <thead><tr><th>Đối tác</th><th>Dự án</th><th>Chiến dịch</th><th>Lịch chi</th><th /></tr></thead>
          <tbody>
            <template v-for="r in rows" :key="r.project_id">
              <tr>
                <td>{{ r.partner || "—" }}</td><td><b>{{ r.project }}</b></td><td>{{ r.campaigns.join(", ") || "—" }}</td>
                <td>{{ describe(r.plan) }}<small v-if="r.source === 'config'" class="bi-muted"> · theo file cấu hình</small></td>
                <td class="n"><button v-if="canEdit && editing !== r.project_id" type="button" class="ghost-btn" @click="edit(r)">Sửa</button></td>
              </tr>
              <tr v-if="editing === r.project_id" class="pp-edit">
                <td colspan="5">
                  <div class="frm-inline">
                    <BiSelect v-model="form.mode" label="Cách chi" :options="[{ value: 'once', label: 'Chi một lần' }, { value: 'split', label: 'Chi tuần + phần còn lại' }]" />
                    <template v-if="form.mode === 'split'">
                      <label class="pp-l">Chi tuần tối đa<input v-model="form.pct" inputmode="decimal" class="pp-n" />% giá trị đơn</label>
                      <BiSelect v-model="form.rest" label="Phần còn lại" :options="[{ value: 'statement', label: 'Sau khi chốt đối soát tháng (T+1)' }, { value: 'day', label: 'Ngày cố định tháng sau' }]" />
                      <label v-if="form.rest === 'day'" class="pp-l">Ngày<input v-model="form.rest_day" inputmode="numeric" class="pp-n" /></label>
                    </template>
                    <button type="button" class="pay-btn" :disabled="busy" @click="save(r)">Lưu</button>
                    <button type="button" class="ghost-btn" @click="editing = ''">Hủy</button>
                  </div>
                </td>
              </tr>
            </template>
            <tr v-if="q.data.value && !rows.length"><td colspan="5" class="v-empty">Chưa có dự án.</td></tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<style scoped>
.pp-edit td { background: #F3F2F1; }
.pp-l { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: #605E5C; }
.pp-n { width: 64px !important; text-align: right; }
</style>
