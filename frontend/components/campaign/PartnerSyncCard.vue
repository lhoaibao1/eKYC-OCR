<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Plus, RefreshCw, Save, Search, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
const props = defineProps<{ projectId: string; advertiserName?: string }>()
type APIConfig = { endpoint: string; rows_path: string; total_path: string; query: Record<string, string>; page_param: string; limit_param: string; page_size: number; filter_field: string; filter_value: string; order_field: string; status_field: string; sale_field: string; sale_missing_zero: boolean; payout_field: string; time_field: string; time_format: string; query_date_format: string; success_field: string; success_value: string; status_map: Record<string, string>; group_field?: string; strict_status?: boolean }
type Config = { enabled: boolean; source: string; merchant: string; since: string; until: string; member_sub: string; click_sub: string; only_field?: string; only_values?: string[] | null; rewrites?: { field: string; from: string; to: string }[] | null; last_run: string; last_note: string; api: APIConfig }
type Data = { config: Config; connection: { url: string; auth: string; has_key: boolean } }
type Result = { fetched: number; created: number; updated: number; unchanged: number; matched: number; failed: number; first_error?: string }
type Preview = { fields: string[]; count: number }
const client = useQueryClient()
const form = reactive({ enabled: false, source: "json", merchant: "", since: "", until: "", member_sub: "", click_sub: "", only_field: "", only_values: [] as string[], rewrites: [] as { field: string; from: string; to: string }[] })
// "Chỉ lấy đơn có …" — typed as a comma list, kept as a list.
const onlyText = computed({
  get: () => form.only_values.join(", "),
  set: (v: string) => { form.only_values = v.split(",").map((x) => x.trim()).filter(Boolean) },
})
const apiForm = reactive<APIConfig>({ endpoint: "", rows_path: "", total_path: "", query: {}, page_param: "", limit_param: "", page_size: 100, filter_field: "", filter_value: "", order_field: "", status_field: "", sale_field: "", sale_missing_zero: false, payout_field: "", time_field: "", time_format: "", query_date_format: "", success_field: "", success_value: "", status_map: {}, group_field: "" })
const queryText = ref("{}")
const query = useQuery({ queryKey: computed(() => ["/api/v1/projects", props.projectId, "sync"]), queryFn: () => api<{ data: Data }>(`/api/v1/projects/${props.projectId}/sync`) })
watch(() => query.data.value?.data.config, (data) => {
  if (!data) return
  Object.assign(form, { enabled: data.enabled, source: data.source, merchant: data.merchant, since: data.since, until: data.until || "", member_sub: data.member_sub, click_sub: data.click_sub, only_field: data.only_field || "", only_values: [...(data.only_values ?? [])], rewrites: (data.rewrites ?? []).map((r) => ({ ...r })) })
  Object.assign(apiForm, data.api ?? {})
  apiForm.page_size = data.api?.page_size || 100
  queryText.value = JSON.stringify(data.api?.query ?? {}, null, 2)
}, { immediate: true })
const busy = ref(false)
const message = ref("")
const result = ref<Result | null>(null)
const preview = ref<Preview | null>(null)
const params = ["sub1", "sub2", "sub3", "sub4", "aff_sub", "utm_source", "utm_medium", "utm_campaign", "utm_content", "utm_term"]
const options = [{ value: "", label: "Không dùng" }, ...params.map((value) => ({ value, label: value }))]
const sources = computed(() => [...(query.data.value?.data.connection.url.includes("api.accesstrade.vn") ? [{ value: "accesstrade", label: "ACCESSTRADE — giao dịch" }] : []), { value: "json", label: "API JSON — cấu hình theo đối tác" }])
const mappings = [{ key: "order_field", label: "Trường mã đơn duy nhất", required: true }, { key: "status_field", label: "Trường trạng thái", required: true }, { key: "sale_field", label: "Trường giá trị đơn (trống = 0)" }, { key: "payout_field", label: "Trường hoa hồng đối tác (trống = 0)" }, { key: "time_field", label: "Trường thời gian giao dịch" }] as const
const lastRun = computed(() => query.data.value?.data.config.last_run ? new Date(query.data.value.data.config.last_run).toLocaleString("vi-VN") : "Chưa đồng bộ")
function payload() {
  let queryParams: unknown
  try { queryParams = JSON.parse(queryText.value) } catch { throw new Error("Tham số phải là JSON, ví dụ {\"pub_id\": \"{pub_id}\"}") }
  if (!queryParams || Array.isArray(queryParams) || typeof queryParams !== "object" || Object.values(queryParams).some((v) => typeof v !== "string")) throw new Error("Mỗi tham số phải có tên và giá trị dạng chữ")
  const statusMap = apiForm.status_map ?? {} // kept as saved; the project tab Trạng thái is the source now
  return { ...form, api: { ...apiForm, page_size: Number(apiForm.page_size || 100), query: queryParams, status_map: statusMap } }
}
async function readPreview() {
  busy.value = true; message.value = ""
  try {
    preview.value = (await api<{ data: Preview }>(`/api/v1/projects/${props.projectId}/sync/preview`, { method: "POST", body: payload() })).data
    toast({ tone: "success", title: `Đọc được ${preview.value.count} bản ghi ở trang đầu` })
  } catch (error) { message.value = errorMessage(error, "Không đọc được API đối tác") }
  finally { busy.value = false }
}
async function save(run = false) {
  busy.value = true; message.value = ""; result.value = null
  try {
    await api(`/api/v1/projects/${props.projectId}/sync`, { method: "PUT", body: payload() })
    if (run) {
      const response = await api<{ data: Result }>(`/api/v1/projects/${props.projectId}/sync/run`, { method: "POST" })
      result.value = response.data
      for (const key of ["/api/v1/conversions", "/api/v1/leads", "/api/v1/advertisers", "/api/v1/reports", "/api/v1/campaigns"]) await client.invalidateQueries({ queryKey: [key] })
      if (response.data.failed) message.value = response.data.first_error || "Một số giao dịch chưa nhập được."
      else toast({ tone: "success", title: `Đã đồng bộ ${response.data.fetched} giao dịch` })
    } else toast({ tone: "success", title: "Đã lưu cấu hình đồng bộ" })
    await query.refetch()
  } catch (error) { message.value = errorMessage(error, "Không đồng bộ được dữ liệu đối tác") }
  finally { busy.value = false }
}
</script>
<template>
  <section class="nova-card sync-card">
    <h2>Đồng bộ đơn / lead từ {{ advertiserName || 'đối tác' }}</h2>
    <p>Dùng kết nối và API key đã lưu ở nhà quảng cáo. Trường dữ liệu có thể khác nhau ở từng đối tác; gán chúng vào cột tại tab “Map cột báo cáo”.</p>
    <LoadingState v-if="query.isPending.value" />
    <ErrorState body="Tải lại trang để thử lại." v-else-if="query.isError.value" :title="errorMessage(query.error.value, 'Không tải được cấu hình đồng bộ')" />
    <form v-else class="sync-card__form" @submit.prevent="save(false)">
      <p class="sync-card__connection">Kết nối: {{ query.data.value?.data.connection.url || 'Chưa có URL API' }} · {{ query.data.value?.data.connection.has_key ? 'Đã lưu API key' : 'Chưa có API key' }}</p>
      <div class="sync-card__grid">
        <Field label="Nguồn dữ liệu"><Select v-model="form.source" :options="sources" placeholder="" /></Field>
        <Field label="Lấy giao dịch từ ngày"><Input v-model="form.since" type="date" /><small>Để trống: 45 ngày gần nhất. API JSON dùng ngày qua tham số {since} / {until} bên dưới.</small></Field>
        <Field label="Đến hết ngày"><Input v-model="form.until" type="date" :min="form.since || undefined" /><small>Để trống: lấy đến hiện tại. Khoảng ngày theo giờ Việt Nam.</small></Field>
      </div>
      <template v-if="form.source === 'accesstrade'">
        <Field label="Mã merchant"><Input v-model="form.merchant" required placeholder="Mã merchant của chiến dịch" /></Field>
        <div class="sync-card__grid">
          <Field label="Tham số mã thành viên"><Select v-model="form.member_sub" :options="options" placeholder="" /></Field>
          <Field label="Tham số mã click của app"><Select v-model="form.click_sub" :options="options" placeholder="" /></Field>
        </div>
      </template>
      <template v-else>
        <div class="sync-card__grid">
          <Field label="Đường dẫn API lấy đơn / lead"><Input v-model="apiForm.endpoint" placeholder="/đường-dẫn-theo-tài-liệu-đối-tác" /><small>Cùng máy chủ với kết nối nhà quảng cáo. Dùng API giao dịch, không dùng danh sách offer.</small></Field>
          <Field label="Đường dẫn danh sách trong JSON"><Input v-model="apiForm.rows_path" placeholder="VD: data.orders; trống nếu trả mảng trực tiếp" /></Field>
        </div>
        <Field label="Định dạng ngày truy vấn"><Select v-model="apiForm.query_date_format" :options="[{ value: '', label: 'YYYY-MM-DD' }, { value: 'dmy_hms', label: 'DD-MM-YYYY HH:mm:ss (HyperLead)' }]" placeholder="" /></Field>
        <Field label="Tham số gọi API (JSON)"><Textarea v-model="queryText" spellcheck="false" /><small>Giá trị hỗ trợ {since}, {until}, {pub_id}, {merchant}, {page}, {limit}. API key được gửi theo cách xác thực đã lưu.</small></Field>
        <div class="sync-card__grid">
          <Field label="Tham số số trang"><Input v-model="apiForm.page_param" placeholder="VD: page; trống nếu API trả đủ" /></Field>
          <Field label="Tham số số bản ghi / trang"><Input v-model="apiForm.limit_param" placeholder="VD: limit" /></Field>
          <Field label="Số bản ghi / trang"><input v-model.number="apiForm.page_size" class="sync-card__number" type="number" min="1" max="1000" /></Field>
          <Field label="Đường dẫn tổng số bản ghi"><Input v-model="apiForm.total_path" placeholder="VD: total; theo tài liệu đối tác" /></Field>
          <Field label="Trường lọc đúng dự án"><Input v-model="apiForm.filter_field" placeholder="Nếu API trả đơn nhiều dự án" /></Field>
          <Field label="Trường xác nhận API thành công"><Input v-model="apiForm.success_field" placeholder="VD: status" /></Field>
          <Field label="Giá trị API thành công"><Input v-model="apiForm.success_value" placeholder="VD: 1" /></Field>
          <Field label="Giá trị lọc"><Input v-model="apiForm.filter_value" placeholder="Mã dự án / campaign của đối tác" /></Field>
        </div>
        <Button type="button" variant="outline" :disabled="busy || !apiForm.endpoint" @click="readPreview"><Search :size="14" /> Đọc thử & lấy tên trường</Button>
        <p v-if="preview">Trang đầu: {{ preview.count }} bản ghi. Các trường: {{ preview.fields.join(', ') || 'Chưa có dữ liệu' }}.</p>
        <datalist :id="`api-fields-${projectId}`"><option v-for="field in preview?.fields || []" :key="field" :value="field" /></datalist>
        <div class="sync-card__grid">
          <Field v-for="m in mappings" :key="m.key" :label="m.label"><Input v-model="apiForm[m.key]" :list="`api-fields-${projectId}`" placeholder="Tên trường hoặc đường dẫn, VD: customer.phone" /></Field>
          <Field label="Định dạng thời gian giao dịch"><Select v-model="apiForm.time_format" :options="[{ value: '', label: 'RFC3339 có múi giờ' }, { value: 'unix_ms', label: 'Unix milliseconds (HyperLead)' }, { value: 'unix', label: 'Unix seconds' }]" placeholder="" /></Field>
          <Field label="Trường mã thành viên"><Input v-model="form.member_sub" :list="`api-fields-${projectId}`" placeholder="Trống nếu đối tác không gửi" /></Field>
          <Field label="Trường mã click của app"><Input v-model="form.click_sub" :list="`api-fields-${projectId}`" placeholder="Trống nếu không có" /></Field>
        </div>
        <label class="sync-card__toggle"><input v-model="apiForm.sale_missing_zero" type="checkbox" /> Đối tác không gửi giá trị đơn: lưu 0; vẫn giữ số tiền khi có</label>
        <p class="sync-card__muted">Trạng thái đối tác được map ở tab <b>Trạng thái</b> của dự án (dùng chung cho Postback và Đồng bộ API).</p>
      </template>
      <div class="sync-card__only">
        <Field label="Chỉ lấy đơn có trường (không bắt buộc)"><Input v-model="form.only_field" :list="`api-fields-${projectId}`" placeholder="VD TinVay: product_category" spellcheck="false" /></Field>
        <Field label="… bằng một trong các giá trị (cách nhau dấu phẩy)"><Input v-model="onlyText" :disabled="!form.only_field" placeholder="VD: High" /></Field>
        <small class="sync-card__muted">Đơn khác giá trị không thuộc dự án này: không nhập, và đơn đã lỡ nhập (chưa gán thành viên, chưa ghi bonus) được gỡ ở lượt đồng bộ sau. Bỏ trống để lấy hết.</small>
      </div>
      <div class="sync-card__rewrites">
        <p class="sync-card__label">Đổi giá trị trước khi lưu <small class="sync-card__muted">VD TinVay: mọi gói ghi thành High — trường <code>product_category</code>, giá trị <code>*</code> → <code>High</code>. Báo cáo, map cột và mức hoa hồng theo mã đều thấy giá trị đã đổi.</small></p>
        <div v-for="(r, i) in form.rewrites" :key="i" class="sync-card__rewrite">
          <Input v-model="r.field" :list="`api-fields-${projectId}`" placeholder="Trường, VD product_category" spellcheck="false" />
          <Input v-model="r.from" placeholder="Giá trị gốc (* = mọi giá trị)" spellcheck="false" />
          <span>→</span>
          <Input v-model="r.to" placeholder="Thành" spellcheck="false" />
          <button type="button" class="sync-card__x" title="Bỏ" @click="form.rewrites.splice(i, 1)"><Trash2 :size="15" /></button>
        </div>
        <button type="button" class="sync-card__addrw" @click="form.rewrites.push({ field: '', from: '*', to: '' })"><Plus :size="14" /> Thêm quy tắc đổi giá trị</button>
      </div>
      <label class="sync-card__toggle"><input v-model="form.enabled" type="checkbox" :disabled="busy" /> Tự đồng bộ mỗi 30 phút</label>
      <div class="sync-card__actions">
        <Button type="submit" variant="outline" :disabled="busy"><Save :size="14" /> Lưu cấu hình</Button>
        <Button type="button" :disabled="busy || (form.source === 'json' && (!apiForm.endpoint || !apiForm.order_field || !apiForm.status_field)) || (form.source === 'accesstrade' && !form.merchant)" @click="save(true)"><RefreshCw :size="14" /> {{ busy ? 'Đang xử lý…' : 'Lưu & đồng bộ ngay' }}</Button>
      </div>
      <p class="sync-card__note">Lượt gần nhất: {{ lastRun }}<br />{{ query.data.value?.data.config.last_note }}</p>
      <p v-if="result" role="status">{{ result.fetched }} giao dịch · {{ result.created }} mới · {{ result.updated }} cập nhật · {{ result.unchanged }} không đổi · {{ result.matched }} khớp Publisher · {{ result.failed }} lỗi</p>
      <p v-if="message" class="sync-card__error" role="alert">{{ message }}</p>
    </form>
  </section>
</template>
<style scoped>
.sync-card, .sync-card__form { display: grid; gap: 16px; min-width: 0; }
.sync-card h2, .sync-card h3 { margin: 0; font-size: 1.08rem; font-weight: 600; }
.sync-card p { margin: 0; font-size: .9rem; overflow-wrap: anywhere; }
.sync-card > p, .sync-card__note, .sync-card small { color: var(--hub-muted, var(--color-body-subtle)); }
.sync-card__grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; }
.sync-card__toggle, .sync-card__actions { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.sync-card__status { display: grid; grid-template-columns: minmax(0,1fr) 20px minmax(0,1fr) 32px; gap: 8px; align-items: center; }
.sync-card__status button { color: #dc2626; }
.sync-card__number { width:100%; border:1px solid var(--color-border-default); border-radius:8px; padding:8px 12px; background:transparent; }
.sync-card__error { color: #dc2626; }
@media(max-width: 640px) { .sync-card__grid { grid-template-columns: 1fr; } }
.sync-card__pick { width: 100%; height: 40px; padding: 0 12px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .9rem; }
.sync-card__muted { display: block; margin-top: 4px; font-size: .78rem; color: var(--hub-muted, var(--color-body-subtle)); }
.sync-card__only { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 12px; }
.sync-card__only small { grid-column: 1 / -1; }
@media (max-width: 640px) { .sync-card__only { grid-template-columns: minmax(0, 1fr); } }
.sync-card__rewrites { display: grid; gap: 8px; }
.sync-card__label { margin: 0; font-size: .9rem; font-weight: 600; }
.sync-card__label small { font-weight: 400; }
.sync-card__label code { padding: 1px 5px; border-radius: 5px; background: color-mix(in srgb, currentColor 7%, transparent); }
.sync-card__rewrite { display: grid; grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr) 16px minmax(0, 1fr) 32px; gap: 8px; align-items: center; }
.sync-card__x { display: inline-grid; place-items: center; width: 32px; height: 32px; border: 0; background: transparent; color: #dc2626; cursor: pointer; }
.sync-card__addrw { justify-self: start; display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border: 1px dashed var(--color-border-default); border-radius: 999px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .86rem; cursor: pointer; }
</style>
