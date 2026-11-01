<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { FileCog, RefreshCw } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Cấu hình (project tab, owner 2026-10-02): each project's integration lives in its own file
// config/projects/<CODE>.json, written from the partner's document. This tab shows it; nothing here is edited.
const props = defineProps<{ projectId: string }>()
type Sync = {
  enabled: boolean; source: string; merchant?: string; since?: string; until?: string; member_sub?: string; click_sub?: string
  only_field?: string; only_values?: string[] | null; rewrites?: { field: string; from: string; to: string }[] | null
  last_run?: string; last_note?: string; api?: Record<string, unknown>
}
type Config = {
  code: string; name?: string; partner?: string; document?: string; note?: string; report?: string
  postback?: { fields?: Record<string, string>; parameters?: { name: string; macro: string }[] }
  sync?: Sync; statuses?: { group_field?: string; values: { value: string; label?: string }[] }; lead_fields?: Record<string, string>
}
const client = useQueryClient()
const query = useQuery({
  queryKey: computed(() => ["/api/v1/projects", props.projectId, "config"]),
  queryFn: () => api<{ data: { file: string; config: Config | null; error?: string } }>(`/api/v1/projects/${props.projectId}/config`),
})
const sync = useQuery({
  queryKey: computed(() => ["/api/v1/projects", props.projectId, "sync"]),
  queryFn: () => api<{ data: { config: Sync } }>(`/api/v1/projects/${props.projectId}/sync`),
})
const leadFields = useQuery({ queryKey: ["/api/v1/lead-fields"], queryFn: () => api<{ data: { key: string; label: string }[] }>("/api/v1/lead-fields") })
const cfg = computed(() => query.data.value?.data.config ?? null)
const fieldLabel = (k: string) => leadFields.data.value?.data.find((f) => f.key === k)?.label ?? k
const coreLabels: Record<string, string> = { external_order_id: "Mã đơn / mã lead", status: "Trạng thái", click_id: "Mã click", sale_amount: "Giá trị đơn", advertiser_payout: "Hoa hồng đối tác trả", publisher_id: "Publisher", customer_group: "Nhóm khách" }
const apiLabels: Record<string, string> = { endpoint: "Đường dẫn API", rows_path: "Danh sách nằm ở", total_path: "Tổng số ở", order_field: "Trường mã đơn", status_field: "Trường trạng thái", sale_field: "Trường giá trị đơn", payout_field: "Trường hoa hồng", time_field: "Trường thời gian", filter_field: "Lọc theo trường", filter_value: "Giá trị lọc", page_param: "Tham số trang", limit_param: "Tham số số dòng", page_size: "Số dòng / trang", success_field: "Trường báo thành công", success_value: "Giá trị thành công", time_format: "Định dạng thời gian", query_date_format: "Định dạng ngày gửi đi" }
const apiRows = computed(() => Object.entries(cfg.value?.sync?.api ?? {}).filter(([k, v]) => k !== "query" && v !== "" && v !== null && v !== false && v !== 0))
const queryRows = computed(() => Object.entries((cfg.value?.sync?.api?.query as Record<string, string> | undefined) ?? {}))
const sourceLabel = (s?: string) => (s === "accesstrade" ? "ACCESSTRADE — API giao dịch" : s === "json" ? "API JSON của đối tác" : s || "—")
const lastRun = computed(() => (sync.data.value?.data.config.last_run ? new Date(sync.data.value.data.config.last_run).toLocaleString("vi-VN") : "Chưa chạy"))

const running = ref(false)
async function runNow() {
  running.value = true
  try {
    const res = (await api<{ data: { fetched: number; failed: number; first_error?: string } }>(`/api/v1/projects/${props.projectId}/sync/run`, { method: "POST" })).data
    for (const k of ["/api/v1/conversions", "/api/v1/leads", "/api/v1/advertisers", "/api/v1/reports", "/api/v1/campaigns"]) await client.invalidateQueries({ queryKey: [k] })
    await sync.refetch()
    if (res.failed) toast({ tone: "error", title: res.first_error || "Một số giao dịch chưa nhập được" })
    else toast({ tone: "success", title: `Đã đồng bộ ${res.fetched} giao dịch` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đồng bộ được") })
  } finally {
    running.value = false
  }
}
</script>
<template>
  <section class="nova-card pcf">
    <header class="pcf__head">
      <span class="pcf__icon"><FileCog :size="20" /></span>
      <div>
        <h2>Cấu hình kết nối đối tác</h2>
        <p v-if="query.data.value?.data.file">File <code>{{ query.data.value.data.file }}</code>, viết theo tài liệu của đối tác. Chỉ xem ở đây; tên, link, bật/tắt, giá và map trạng thái sửa ở các tab khác.</p>
      </div>
    </header>

    <p v-if="query.data.value?.data.error" class="pcf__error" role="alert">File cấu hình bị lỗi nên chưa được áp dụng: {{ query.data.value.data.error }}</p>
    <div v-else-if="!cfg" class="pcf__empty">
      <b>Dự án chưa có file cấu hình.</b>
      <p>Gửi tài liệu API / postback của đối tác để viết file <code>config/projects/&lt;MÃ&gt;.json</code> cho dự án này. Chưa có file thì dự án chưa nhận dữ liệu tự động.</p>
    </div>

    <template v-if="cfg">
      <p v-if="cfg.note" class="pcf__note">{{ cfg.note }}</p>
      <dl class="pcf__dl">
        <div><dt>Mã chiến dịch</dt><dd><code>{{ cfg.code }}</code></dd></div>
        <div><dt>Đối tác</dt><dd>{{ cfg.partner || "—" }}</dd></div>
        <div><dt>Báo cáo</dt><dd>{{ cfg.report === "deeplink" ? "Lead FE Credit (tách riêng)" : "Đơn hàng / Lead" }}</dd></div>
        <div class="pcf__wide"><dt>Theo tài liệu</dt><dd>{{ cfg.document || "—" }}</dd></div>
      </dl>

      <h3>Postback đối tác gửi về</h3>
      <table v-if="Object.keys(cfg.postback?.fields ?? {}).length || (cfg.postback?.parameters ?? []).length" class="pcf__table">
        <thead><tr><th>Trường hệ thống</th><th>Tham số đối tác</th></tr></thead>
        <tbody>
          <tr v-for="(v, k) in cfg.postback?.fields ?? {}" :key="k"><td>{{ coreLabels[k] ?? k }}</td><td><code>{{ v }}</code></td></tr>
          <tr v-for="p in cfg.postback?.parameters ?? []" :key="p.name"><td><code>{{ p.name }}</code></td><td><code>{{ p.macro }}</code></td></tr>
        </tbody>
      </table>
      <p v-else class="pcf__muted">Dùng tên mặc định: <code>external_order_id</code>, <code>status</code>, <code>sale_amount</code>.</p>

      <h3>Đồng bộ API</h3>
      <template v-if="cfg.sync">
        <dl class="pcf__dl">
          <div><dt>Trạng thái</dt><dd><b :class="cfg.sync.enabled ? 'pcf__on' : 'pcf__off'">{{ cfg.sync.enabled ? "Bật — khoảng 2–3 phút một lần" : "Tắt" }}</b></dd></div>
          <div><dt>Nguồn</dt><dd>{{ sourceLabel(cfg.sync.source) }}</dd></div>
          <div v-if="cfg.sync.merchant"><dt>Merchant</dt><dd><code>{{ cfg.sync.merchant }}</code></dd></div>
          <div v-if="cfg.sync.since"><dt>Lấy từ ngày</dt><dd>{{ cfg.sync.since }}{{ cfg.sync.until ? ` đến ${cfg.sync.until}` : "" }}</dd></div>
          <div v-if="cfg.sync.member_sub"><dt>Mã thành viên ở</dt><dd><code>{{ cfg.sync.member_sub }}</code></dd></div>
          <div v-if="cfg.sync.click_sub"><dt>Mã click ở</dt><dd><code>{{ cfg.sync.click_sub }}</code></dd></div>
          <div v-if="cfg.sync.only_field"><dt>Chỉ lấy đơn có</dt><dd><code>{{ cfg.sync.only_field }}</code> = {{ (cfg.sync.only_values ?? []).join(", ") }}</dd></div>
          <div v-for="r in cfg.sync.rewrites ?? []" :key="r.field + r.from"><dt>Đổi giá trị</dt><dd><code>{{ r.field }}</code>: {{ r.from === "*" ? "mọi giá trị" : r.from }} → <b>{{ r.to }}</b></dd></div>
          <div v-for="[k, v] in apiRows" :key="k"><dt>{{ apiLabels[k] ?? k }}</dt><dd><code>{{ v }}</code></dd></div>
          <div v-if="queryRows.length" class="pcf__wide"><dt>Tham số gửi kèm</dt><dd><span v-for="[k, v] in queryRows" :key="k" class="pcf__chip"><code>{{ k }}</code> = <code>{{ v }}</code></span></dd></div>
        </dl>
        <div class="pcf__run">
          <span>Lần chạy gần nhất: <b>{{ lastRun }}</b><template v-if="sync.data.value?.data.config.last_note"> — {{ sync.data.value.data.config.last_note }}</template></span>
          <NuxtLink :to="{ path: '/partner/projects/tools/api-test', query: { project: projectId } }" class="pcf__test">Test API (chỉ đọc)</NuxtLink>
          <Button v-if="cfg.sync.enabled" type="button" variant="outline" :disabled="running" @click="runNow"><RefreshCw :size="14" /> {{ "Đồng bộ ngay" }}</Button>
        </div>
      </template>
      <p v-else class="pcf__muted">Không đồng bộ qua API.</p>

      <h3>Trạng thái đối tác</h3>
      <p v-if="cfg.statuses?.values?.length" class="pcf__muted">{{ cfg.statuses.values.length }} giá trị{{ cfg.statuses.group_field ? `, nhóm theo “${cfg.statuses.group_field}”` : "" }}. Chọn trạng thái bên mình cho từng giá trị ở tab <b>Trạng thái</b>.</p>
      <p v-else class="pcf__muted">File chưa liệt kê; giá trị đối tác gửi về được thêm dần ở tab <b>Trạng thái</b>.</p>

      <h3>Cột báo cáo</h3>
      <table v-if="Object.keys(cfg.lead_fields ?? {}).length" class="pcf__table">
        <thead><tr><th>Cột</th><th>Lấy từ trường đối tác</th></tr></thead>
        <tbody><tr v-for="(v, k) in cfg.lead_fields" :key="k"><td>{{ fieldLabel(String(k)) }}</td><td><code>{{ v }}</code></td></tr></tbody>
      </table>
      <p v-else class="pcf__muted">Chưa gán cột nào.</p>

      <details class="pcf__raw">
        <summary>Xem nội dung file</summary>
        <pre>{{ JSON.stringify(cfg, null, 2) }}</pre>
      </details>
    </template>
  </section>
</template>
<style scoped>
.pcf { display: grid; gap: 12px; }
.pcf :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.pcf__head { display: flex; gap: 12px; align-items: flex-start; }
.pcf__head h2 { margin: 0; font-size: 1.05rem; font-weight: 600; color: inherit; }
.pcf__head p { margin: 4px 0 0; font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pcf__icon { flex: none; display: grid; place-items: center; width: 40px; height: 40px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); }
.pcf h3 { margin: 10px 0 0; padding-top: 12px; border-top: 1px solid var(--color-border-default); font-size: .98rem; font-weight: 600; color: inherit; }
.pcf code { padding: 1px 6px; border-radius: 5px; background: color-mix(in srgb, currentColor 7%, transparent); font-size: .82rem; word-break: break-word; }
.pcf__dl { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 24px; margin: 0; }
.pcf__dl dt { font-size: .76rem; text-transform: uppercase; letter-spacing: .03em; color: var(--hub-muted, var(--color-body-subtle)); }
.pcf__dl dd { margin: 3px 0 0; font-size: .92rem; }
.pcf__wide { grid-column: 1 / -1; }
.pcf__table { width: 100%; border-collapse: collapse; font-size: .88rem; }
.pcf__table th, .pcf__table td { text-align: left; padding: 7px 8px; border-bottom: 1px solid var(--color-border-default); }
.pcf__table th { font-size: .76rem; font-weight: 600; text-transform: uppercase; letter-spacing: .03em; color: var(--hub-muted, var(--color-body-subtle)); }
.pcf__muted { margin: 0; font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pcf__error { margin: 0; padding: 10px 12px; border-radius: 10px; background: color-mix(in srgb, #dc2626 10%, transparent); color: #dc2626; font-size: .88rem; }
.pcf__empty { padding: 14px; border: 1px dashed var(--color-border-default); border-radius: 12px; }
.pcf__empty p { margin: 6px 0 0; font-size: .88rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pcf__note { margin: 0; padding: 10px 12px; border-radius: 10px; background: color-mix(in srgb, #b45309 10%, transparent); font-size: .88rem; }
.pcf__on { color: #15803d; } .pcf__off { color: #b45309; }
.pcf__chip { display: inline-flex; gap: 4px; align-items: center; margin: 0 6px 4px 0; }
.pcf__test { margin-left: auto; font-weight: 600; color: var(--hub-accent, #6d4aff); text-decoration: none; }
.pcf__run { display: flex; flex-wrap: wrap; gap: 10px; justify-content: space-between; align-items: center; padding: 10px 12px; border-radius: 10px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 5%, transparent); font-size: .86rem; }
.pcf__raw summary { cursor: pointer; font-size: .88rem; font-weight: 600; }
.pcf__raw pre { margin: 8px 0 0; padding: 12px; max-height: 420px; overflow: auto; border-radius: 10px; background: color-mix(in srgb, currentColor 5%, transparent); font-size: .78rem; }
@media (max-width: 720px) { .pcf__dl { grid-template-columns: minmax(0, 1fr); } }
</style>
