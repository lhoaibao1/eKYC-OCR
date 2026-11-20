<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { FileUp } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { full } from "~/lib/bi"

// Nhập báo cáo (owner, 2026-11-20: "import report … là file raw có full các trường như link … click id … sub/var …
// Thêm 1 tab riêng trong Bi là import"). The partner's own report file, read the way the API sync reads the partner:
// map its columns once (remembered per project), map its statuses, check, then import — orders already in are updated.
type Column = { key: string; name: string; samples: string[] | null }
type Map = { order: string; status: string; sale: string; payout: string; time: string; click: string; member: string; click_time: string; visit_ip: string; lead: Record<string, string>; statuses: Record<string, string> }
type StatusValue = { value: string; count: number; to: string }
type Inspect = { columns: Column[]; rows: number; map: Map; status_values: StatusValue[]; statuses: { key: string; label: string; base: string }[]; fields: { key: string; label: string }[] }
type Row = { row: number; order: string; status: string; sale_amount: number; member: string; matched_by: string; action: string; error?: string }

const props = defineProps<{ campaigns: { code: string; name: string }[] }>()
const client = useQueryClient()
const campaign = ref("")
const file = ref<File | null>(null)
const info = ref<Inspect | null>(null)
const map = ref<Map | null>(null)
const result = ref<{ rows: Row[]; counts: Record<string, number>; committed: boolean } | null>(null)
const busy = ref(false)
const ACTION: Record<string, string> = { new: "Tạo mới", update: "Cập nhật", created: "Đã tạo", updated: "Đã cập nhật", unchanged: "Không đổi", error: "Lỗi" }
const BASE: Record<string, string> = { pending: "Chờ duyệt", hold: "Tạm giữ", approved: "Đã duyệt", rejected: "Từ chối", cancelled: "Đã hủy" }
const TARGETS: [keyof Map, string, string][] = [
  ["order", "Mã đơn *", "Mã chuyển đổi / mã đơn của đối tác (AccessTrade: conversion_id)"],
  ["status", "Trạng thái", "Cột trạng thái đơn của đối tác"],
  ["sale", "Giá trị đơn", "Số tiền đơn / giải ngân"],
  ["payout", "Hoa hồng đối tác", "Đối tác trả cho mình"],
  ["time", "Thời gian đơn", "Lúc phát sinh đơn"],
  ["member", "Mã thành viên (sub / var)", "Cột chứa mã RD của sale, ví dụ sub1"],
  ["click", "Click id của HUB", "Để trống = tìm clk_… trong mọi cột"],
  ["click_time", "Giờ click", "Tìm sale theo giờ click khi không có mã"],
  ["visit_ip", "IP khách", "Đi cùng giờ click"],
]
const colOptions = computed(() => (info.value?.columns ?? []).map((c) => ({ value: c.key, label: c.samples?.length ? `${c.name} — ${c.samples.join(", ")}` : c.name })))
const statusOptions = computed(() => {
  const own = (info.value?.statuses ?? []).map((s) => ({ value: s.key, label: `${s.label} (${BASE[s.base] ?? s.base})` }))
  return [...Object.entries(BASE).filter(([k]) => k !== "cancelled").map(([value, label]) => ({ value, label })), ...own]
})
const unmapped = computed(() => (info.value?.status_values ?? []).filter((v) => map.value?.status && !map.value.statuses[v.value]).length)

function pick(e: Event) {
  file.value = (e.target as HTMLInputElement).files?.[0] ?? null
  info.value = map.value = result.value = null
}
function form(extra: Record<string, string> = {}) {
  const fd = new FormData()
  fd.append("file", file.value!)
  fd.append("campaign_code", campaign.value)
  for (const [k, v] of Object.entries(extra)) fd.append(k, v)
  return fd
}
async function inspect() {
  if (!file.value || !campaign.value) return
  busy.value = true
  try {
    const out = await api<{ data: Inspect }>("/api/v1/tenant/reconcile/import/inspect", { method: "POST", body: form() })
    info.value = out.data
    const m = out.data.map
    m.statuses = Object.fromEntries(out.data.status_values.filter((v) => v.to).map((v) => [v.value, v.to]))
    m.lead ||= {}
    map.value = m
    result.value = null
  } catch (e) {
    toast({ tone: "error", title: errorMessage(e, "Không đọc được file") })
  } finally {
    busy.value = false
  }
}
async function run(commit: boolean) {
  if (!map.value) return
  busy.value = true
  try {
    const out = await api<{ data: { rows: Row[]; counts: Record<string, number>; committed: boolean } }>(`/api/v1/tenant/reconcile/import/run${commit ? "?commit=1" : ""}`, { method: "POST", body: form({ map: JSON.stringify(map.value) }) })
    result.value = out.data
    if (commit) {
      const c = out.data.counts
      toast({ tone: "success", title: `Đã nhập: ${c.created ?? 0} tạo mới, ${c.updated ?? 0} cập nhật${c.error ? `, ${c.error} lỗi` : ""}` })
      await client.invalidateQueries({ queryKey: ["/api/v1/tenant/reconcile/conversions"] })
    }
  } catch (e) {
    toast({ tone: "error", title: errorMessage(e, "Không nhập được báo cáo") })
  } finally {
    busy.value = false
  }
}
watch(campaign, () => { info.value = map.value = result.value = null })
</script>

<template>
  <div class="bi-page">
    <section class="ri__panel">
      <h5>Nhập báo cáo đối tác</h5>
      <p class="ri__hint">Tải nguyên file báo cáo đối tác xuất (.xlsx hoặc .csv, đủ mọi cột: link, click id, sub, var…). Hệ thống đọc như đồng bộ API: tìm sale theo click id / mã thành viên / giờ click, map trạng thái, đơn đã có thì cập nhật, mọi cột lưu vào Tham số đối tác, postback cho Partner chạy như đơn API.</p>
      <div class="ri__row">
        <label><span>Chiến dịch *</span><BiSelect v-model="campaign" label="Chiến dịch" placeholder="Chọn chiến dịch" :options="props.campaigns.map((c) => ({ value: c.code, label: `${c.code} — ${c.name}` }))" /></label>
        <label><span>File báo cáo *</span><input type="file" accept=".xlsx,.csv" @change="pick" /></label>
        <button type="button" class="pay-btn" :disabled="busy || !file || !campaign" @click="inspect"><FileUp :size="14" /> Đọc file</button>
      </div>
    </section>

    <template v-if="info && map">
      <section class="ri__panel">
        <h5>1. Map cột · {{ info.rows.toLocaleString("vi-VN") }} dòng · {{ info.columns.length }} cột</h5>
        <p class="ri__hint">Đã gợi ý theo tên cột và cấu hình dự án; lần sau nhập cùng dự án sẽ nhớ.</p>
        <div class="ri__grid">
          <label v-for="t in TARGETS" :key="t[0]"><span>{{ t[1] }}</span>
            <BiSelect v-model="(map as any)[t[0]]" :label="t[1]" clearable :placeholder="t[0] === 'click' ? 'Tìm trong mọi cột' : 'Không dùng'" :options="colOptions" />
            <small>{{ t[2] }}</small>
          </label>
        </div>
        <details class="ri__more">
          <summary>Trường báo cáo (tên khách, SĐT, sản phẩm…)</summary>
          <div class="ri__grid">
            <label v-for="f in info.fields" :key="f.key"><span>{{ f.label }}</span><BiSelect v-model="map.lead[f.key]" :label="f.label" clearable placeholder="Không dùng" :options="colOptions" /></label>
          </div>
        </details>
      </section>

      <section v-if="map.status && info.status_values.length" class="ri__panel">
        <h5>2. Map trạng thái<template v-if="unmapped"> · còn {{ unmapped }} giá trị chưa map</template></h5>
        <table class="ri__table">
          <thead><tr><th>Trạng thái trong file</th><th class="n">Số dòng</th><th>Trạng thái của mình</th></tr></thead>
          <tbody>
            <tr v-for="v in info.status_values" :key="v.value">
              <td class="is-code">{{ v.value }}</td><td class="n">{{ v.count }}</td>
              <td><BiSelect v-model="map.statuses[v.value]" :label="v.value" placeholder="Chọn trạng thái" :options="statusOptions" /></td>
            </tr>
          </tbody>
        </table>
      </section>

      <section class="ri__panel">
        <h5>3. Kiểm tra rồi nhập</h5>
        <div class="ri__row">
          <button type="button" class="ghost-btn" :disabled="busy || !map.order" @click="run(false)">Kiểm tra</button>
          <button type="button" class="pay-btn" :disabled="busy || !result || result.committed || !map.order" @click="run(true)">Nhập báo cáo</button>
          <span v-if="result" class="ri__sum">
            <template v-for="(n, k) in result.counts" :key="k"><b>{{ n }}</b> {{ ACTION[k] || k }} · </template>
          </span>
        </div>
        <div v-if="result" class="ri__scroll">
          <table class="ri__table">
            <thead><tr><th>Dòng</th><th>Mã đơn</th><th>Trạng thái</th><th class="n">Giá trị</th><th>Sale</th><th>Tìm sale theo</th><th>Kết quả</th></tr></thead>
            <tbody>
              <tr v-for="r in result.rows" :key="r.row" :class="{ 'is-bad': r.action === 'error' }">
                <td>{{ r.row }}</td><td class="is-code">{{ r.order || "—" }}</td><td>{{ BASE[r.status] || r.status || "—" }}</td><td class="n">{{ full(r.sale_amount) }}</td>
                <td>{{ r.member || "—" }}</td><td>{{ r.matched_by || "—" }}</td><td>{{ r.error || ACTION[r.action] || r.action }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.ri__panel { min-width: 0; background: #fff; border: 1px solid #E1DFDD; margin-bottom: 12px; font-size: 13px; color: #252423; }
.ri__panel > h5 { margin: 0; padding: 8px 16px; background: #F3F2F1; border-bottom: 1px solid #E1DFDD; font-size: 12px; font-weight: 600; letter-spacing: .4px; text-transform: uppercase; color: #323130; }
.ri__hint { margin: 10px 16px 0; font-size: 12px; color: #605E5C; }
.ri__row { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 10px 12px; padding: 12px 16px 14px; }
.ri__row label { display: grid; gap: 4px; min-width: 260px; }
.ri__row label > span, .ri__grid label > span { font-size: 12px; color: #605E5C; }
.ri__grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 12px 16px; padding: 12px 16px 14px; }
.ri__grid label { display: grid; gap: 4px; }
.ri__grid small { color: #8A8886; font-size: 11px; }
.ri__more { padding: 0 16px 12px; }
.ri__more summary { cursor: pointer; color: #005A9E; font-size: 12px; }
.ri__sum { font-size: 12px; color: #323130; }
.ri__scroll { max-height: 460px; overflow: auto; border-top: 1px solid #EDEBE9; }
.ri__table { width: 100%; border-collapse: collapse; font-size: 12px; }
.ri__table th, .ri__table td { padding: 6px 12px; border-bottom: 1px solid #EDEBE9; text-align: left; white-space: nowrap; vertical-align: middle; }
.ri__table th { position: sticky; top: 0; background: #FAF9F8; color: #605E5C; font-weight: 600; z-index: 1; }
.ri__table .n { text-align: right; }
.ri__table .is-code { font-family: ui-monospace, Consolas, monospace; }
.ri__table tr.is-bad td { color: #A4262C; }
</style>
