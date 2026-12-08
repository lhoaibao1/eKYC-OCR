<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Download, FileCog, Pencil, RefreshCw } from "lucide-vue-next"
import { api, ApiError } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { pullNow, pullSummary } from "~/lib/pullNow"
import { askConfirm } from "~/composables/useConfirm"
import { toast } from "~/stores/toast"

// Cấu hình (project tab, owner 2026-10-02): each project's integration lives in its own file
// config/projects/<CODE>.json, written from the partner's document. This tab shows it. With release item
// sync_tren_web (owner, 2026-11-13: "setting cài đặt api bắt sửa file thì ai rảnh") the sync block's on/off, merchant,
// dates and member / click parameter are edited here (saved into the file), and "Kéo đơn ngay" pulls for real.
const props = defineProps<{ projectId: string }>()
type Sync = {
  enabled: boolean; source: string; merchant?: string; since?: string; until?: string; member_sub?: string; click_sub?: string
  only_field?: string; only_values?: string[] | null; member_defaults?: Record<string, string> | null; rewrites?: { field: string; from: string; to: string }[] | null
  last_run?: string; last_note?: string; api?: Record<string, unknown>
}
type Config = {
  code: string; name?: string; partner?: string; document?: string; note?: string; report?: string
  postback?: { fields?: Record<string, string>; parameters?: { name: string; macro: string }[] }
  sync?: Sync; statuses?: { group_field?: string; values: { value: string; label?: string }[] }; lead_fields?: Record<string, string>
}
const client = useQueryClient()
type LastEdit = { by: string; at: string; changed?: Record<string, [unknown, unknown]> }
type ConfigView = { file: string; config: Config | null; error?: string; stamp?: string; uat?: boolean; editable?: boolean; merchant_ids?: boolean; last_edit?: LastEdit }
const query = useQuery({
  queryKey: computed(() => ["/api/v1/projects", props.projectId, "config"]),
  queryFn: () => api<{ data: ConfigView }>(`/api/v1/projects/${props.projectId}/config`),
})
const sync = useQuery({
  queryKey: computed(() => ["/api/v1/projects", props.projectId, "sync"]),
  queryFn: () => api<{ data: { config: Sync; running?: boolean } }>(`/api/v1/projects/${props.projectId}/sync`),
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

const { feature } = useFeatures()
const syncWeb = computed(() => feature("sync_tren_web"))
const view = computed(() => query.data.value?.data)
const uat = computed(() => Boolean(view.value?.uat))
const lastEdit = computed(() => {
  const e = view.value?.last_edit
  return e ? `${e.by || "—"} lúc ${new Date(e.at).toLocaleString("vi-VN")}` : ""
})

// ---- Sửa đồng bộ API (sync_tren_web) ----
const subOptions = ["sub1", "sub2", "sub3", "sub4", "aff_sub", "utm_source", "utm_medium", "utm_campaign", "utm_content", "utm_term"].map((v) => ({ value: v, label: v }))
const clickOptions = [{ value: "", label: "Không dùng" }, ...subOptions]
const onOptions = [{ value: "on", label: "Bật — tự kéo đơn khoảng 2–3 phút một lần" }, { value: "off", label: "Tắt" }]
type Form = { enabled: string; merchant: string; since: string; until: string; member_sub: string; click_sub: string }
const editing = ref(false)
const saving = ref(false)
const form = reactive<Form>({ enabled: "off", merchant: "", since: "", until: "", member_sub: "", click_sub: "" })
const isAT = computed(() => cfg.value?.sync?.source === "accesstrade")
function startEdit() {
  const c = cfg.value?.sync
  if (!c) return
  Object.assign(form, { enabled: c.enabled ? "on" : "off", merchant: c.merchant ?? "", since: c.since ?? "", until: c.until ?? "", member_sub: c.member_sub ?? "", click_sub: c.click_sub ?? "" })
  editing.value = true
  if (isAT.value && !uat.value) loadMerchants(false)
}
// A merchant code has no spaces; "Tên hiển thị--902" is the name ACCESSTRADE shows on its site, not the code.
const merchantWarn = computed(() => (isAT.value && form.merchant && (/\s/.test(form.merchant.trim()) || /--\d+$/.test(form.merchant.trim())) ? "Có vẻ là tên hiển thị, không phải mã merchant" : ""))

type Merchant = { code: string; count: number; first: string; last: string; used_by?: string[] }
const merchants = ref<Merchant[]>([])
const merchantsInfo = ref("")
let merchantTimer: ReturnType<typeof setTimeout> | undefined
async function loadMerchants(refresh: boolean) {
  clearTimeout(merchantTimer)
  try {
    const d = (await api<{ data: { items: Merchant[]; running?: boolean; fetched_at?: string; total?: number; days?: number; error?: string } }>(`/api/v1/projects/${props.projectId}/sync/merchants${refresh ? "?refresh=1" : ""}`)).data
    merchants.value = d.items ?? []
    merchantsInfo.value = d.error ? `Không đọc được danh sách: ${d.error}` : d.fetched_at ? `${d.total ?? 0} giao dịch ${d.days ?? 14} ngày gần nhất, đọc lúc ${new Date(d.fetched_at).toLocaleTimeString("vi-VN")}` : ""
    if (d.running && editing.value) merchantTimer = setTimeout(() => loadMerchants(false), 3000)
  } catch (err) {
    merchantsInfo.value = errorMessage(err, "Không đọc được danh sách merchant")
  }
}
onBeforeUnmount(() => clearTimeout(merchantTimer))
const merchantOptions = computed(() => merchants.value.map((m) => ({
  value: m.code,
  label: m.code,
  hint: `${m.count} giao dịch (${m.first} → ${m.last})${m.used_by?.length ? ` · đang dùng ở dự án ${m.used_by.join(", ")}` : ""}`,
})))

async function save() {
  const c = cfg.value?.sync
  const stamp = view.value?.stamp
  if (!c || !stamp || saving.value) return
  const next = { enabled: form.enabled === "on", merchant: form.merchant.trim(), since: form.since, until: form.until, member_sub: form.member_sub, click_sub: form.click_sub }
  const patch: Record<string, unknown> = {}
  if (next.enabled !== c.enabled) patch.enabled = next.enabled
  for (const k of ["merchant", "since", "until", "member_sub", "click_sub"] as const) if (next[k] !== (c[k] ?? "")) patch[k] = next[k]
  if (!Object.keys(patch).length) {
    editing.value = false
    return
  }
  if ("enabled" in patch && !(await askConfirm(next.enabled
    ? { kind: "warning", title: "Bật đồng bộ API?", body: `HUB sẽ tự kéo đơn thật của ${next.merchant ? `merchant “${next.merchant}”` : "đối tác"} khoảng 2–3 phút một lần và ghi vào HUB.`, ok: "Bật đồng bộ" }
    : { kind: "warning", title: "Tắt đồng bộ API?", body: "HUB ngừng tự kéo đơn của dự án này. Đơn đã có giữ nguyên.", ok: "Tắt đồng bộ" }))) return
  if ("merchant" in patch && !(await askConfirm({ kind: "warning", title: "Đổi merchant?", body: `Từ “${c.merchant || "—"}” sang “${next.merchant || "—"}”. Lượt đồng bộ sau chỉ kéo đơn của merchant mới; đơn đã có giữ nguyên.`, ok: "Đổi merchant" }))) return
  if ("since" in patch && next.since && (!c.since || next.since < c.since) && !(await askConfirm({ kind: "warning", title: "Lùi ngày bắt đầu?", body: `Lượt đồng bộ sau kéo lại đơn từ ${next.since} — nhiều trang hơn, chậm hơn; đơn đã có được cập nhật theo đối tác.`, ok: "Lùi ngày" }))) return
  saving.value = true
  try {
    await api(`/api/v1/projects/${props.projectId}/config/sync`, { method: "PATCH", body: { stamp, ...patch } })
    toast({ tone: "success", title: "Đã lưu vào file cấu hình" })
    editing.value = false
    await Promise.all([query.refetch(), sync.refetch()])
  } catch (err) {
    if (err instanceof ApiError && err.code === "stale") {
      toast({ tone: "error", title: "File vừa được sửa ở nơi khác — đã tải lại, sửa lại giúp" })
      await query.refetch()
      startEdit()
    } else toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}

// ---- Kéo đơn ngay ----
const pulling = ref(false)
const pullLine = ref("")
async function pull() {
  if (pulling.value) return
  pulling.value = true
  pullLine.value = ""
  try {
    const res = await pullNow(props.projectId)
    pullLine.value = pullSummary(res, cfg.value?.sync?.merchant)
    for (const k of ["/api/v1/conversions", "/api/v1/leads", "/api/v1/advertisers", "/api/v1/reports", "/api/v1/campaigns"]) await client.invalidateQueries({ queryKey: [k] })
    toast({ tone: res.failed ? "error" : "success", title: pullLine.value })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, err instanceof Error ? err.message : "Không kéo được đơn") })
  } finally {
    pulling.value = false
    await sync.refetch()
  }
}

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

const { locked } = useAdminCatalog() // Admin owns this setting (owner, 2026-12-08): read-only here
</script>
<template>
  <section class="nova-card pcf">
    <header class="pcf__head">
      <span class="pcf__icon"><FileCog :size="20" /></span>
      <div>
        <h2>Cấu hình kết nối đối tác</h2>
        <p v-if="query.data.value?.data.file && view?.editable">File <code>{{ query.data.value.data.file }}</code>, viết theo tài liệu của đối tác. Phần Đồng bộ API sửa được ở đây (lưu thẳng vào file); phần khác chỉ xem. Tên, link, bật/tắt chiến dịch, giá và map trạng thái sửa ở các tab khác.</p>
        <p v-else-if="query.data.value?.data.file">File <code>{{ query.data.value.data.file }}</code>, viết theo tài liệu của đối tác. Chỉ xem ở đây; tên, link, bật/tắt, giá và map trạng thái sửa ở các tab khác.</p>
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
        <form v-if="editing" class="pcf__form" @submit.prevent="save">
          <p v-if="uat" class="pcf__uat">UAT: sửa chỉ có hiệu lực ở UAT, lần đẩy UAT sau sẽ thay bằng file của Prod.</p>
          <Field label="Đồng bộ"><Select v-model="form.enabled" :options="onOptions" placeholder="" /></Field>
          <Field label="Nguồn"><p class="pcf__static">{{ sourceLabel(cfg.sync.source) }}</p></Field>
          <Field v-if="isAT" label="Mã merchant" class="pcf__wide">
            <Combobox v-model="form.merchant" :options="merchantOptions" placeholder="Gõ hoặc chọn mã merchant" allow-custom :clearable="false" />
            <p v-if="merchantWarn" class="pcf__warn">{{ merchantWarn }}</p>
            <p class="pcf__hint">
              <template v-if="uat">UAT không gọi API đối tác nên không có danh sách merchant; gõ tay mã merchant.</template>
              <template v-else>Danh sách = merchant ACCESSTRADE thật sự trả về trên key của nhà quảng cáo. {{ merchantsInfo }} <button type="button" class="pcf__link" @click="loadMerchants(true)">Đọc lại</button></template>
            </p>
          </Field>
          <Field v-else-if="view?.merchant_ids" label="Mã offer" class="pcf__wide">
            <Input v-model="form.merchant" placeholder="VD 2847 — nhiều mã cách nhau dấu phẩy" />
            <p class="pcf__hint">Mã offer bên đối tác (số). Đồng bộ chỉ kéo đơn của các offer này; để trống thì không kéo được đơn.</p>
          </Field>
          <Field v-else label="Giá trị merchant" class="pcf__wide">
            <Input v-model="form.merchant" placeholder="Để trống nếu API không dùng {merchant}" />
            <p class="pcf__hint">Giá trị thay vào <code>{merchant}</code> trong API.</p>
          </Field>
          <Field label="Lấy từ ngày">
            <div class="pcf__date"><DatePicker v-model="form.since" /><button v-if="form.since" type="button" class="pcf__link" @click="form.since = ''">Bỏ</button></div>
          </Field>
          <Field label="Đến ngày">
            <div class="pcf__date"><DatePicker v-model="form.until" /><button v-if="form.until" type="button" class="pcf__link" @click="form.until = ''">Bỏ</button></div>
          </Field>
          <template v-if="isAT">
            <Field label="Mã thành viên ở"><Select v-model="form.member_sub" :options="subOptions" placeholder="Chọn tham số" /></Field>
            <Field label="Mã click ở"><Select v-model="form.click_sub" :options="clickOptions" placeholder="Không dùng" /></Field>
          </template>
          <template v-else>
            <Field label="Mã thành viên ở"><Input v-model="form.member_sub" placeholder="Tên trường" /></Field>
            <Field label="Mã click ở"><Input v-model="form.click_sub" placeholder="Tên trường" /></Field>
          </template>
          <p class="pcf__hint pcf__wide">Chỉ lấy đơn có, Mặc định thành viên, đường dẫn API và đổi giá trị vẫn chỉ sửa trong file.</p>
          <div class="pcf__actions pcf__wide">
            <Button type="submit" :disabled="saving">Lưu</Button>
            <Button type="button" variant="outline" :disabled="saving" @click="editing = false">Huỷ</Button>
          </div>
        </form>
        <dl v-else class="pcf__dl">
          <div><dt>Trạng thái</dt><dd><b :class="cfg.sync.enabled ? 'pcf__on' : 'pcf__off'">{{ cfg.sync.enabled ? "Bật — khoảng 2–3 phút một lần" : "Tắt" }}</b></dd></div>
          <div><dt>Nguồn</dt><dd>{{ sourceLabel(cfg.sync.source) }}</dd></div>
          <div v-if="cfg.sync.merchant"><dt>Merchant</dt><dd><code>{{ cfg.sync.merchant }}</code></dd></div>
          <div v-if="cfg.sync.since"><dt>Lấy từ ngày</dt><dd>{{ cfg.sync.since }}{{ cfg.sync.until ? ` đến ${cfg.sync.until}` : "" }}</dd></div>
          <div v-if="cfg.sync.member_sub"><dt>Mã thành viên ở</dt><dd><code>{{ cfg.sync.member_sub }}</code></dd></div>
          <div v-if="cfg.sync.click_sub"><dt>Mã click ở</dt><dd><code>{{ cfg.sync.click_sub }}</code></dd></div>
          <div v-if="cfg.sync.only_field"><dt>Chỉ lấy đơn có</dt><dd><code>{{ cfg.sync.only_field }}</code> = {{ (cfg.sync.only_values ?? []).join(", ") }}</dd></div>
          <div v-for="(rd, code) in syncWeb ? cfg.sync.member_defaults ?? {} : {}" :key="code"><dt>Mặc định thành viên</dt><dd><code>{{ code }}…</code> → <code>{{ rd }}</code></dd></div>
          <div v-for="r in cfg.sync.rewrites ?? []" :key="r.field + r.from"><dt>Đổi giá trị</dt><dd><code>{{ r.field }}</code>: {{ r.from === "*" ? "mọi giá trị" : r.from }} → <b>{{ r.to }}</b></dd></div>
          <div v-for="[k, v] in apiRows" :key="k"><dt>{{ apiLabels[k] ?? k }}</dt><dd><code>{{ v }}</code></dd></div>
          <div v-if="queryRows.length" class="pcf__wide"><dt>Tham số gửi kèm</dt><dd><span v-for="[k, v] in queryRows" :key="k" class="pcf__chip"><code>{{ k }}</code> = <code>{{ v }}</code></span></dd></div>
        </dl>
        <p v-if="syncWeb && lastEdit && !editing" class="pcf__muted">Sửa lần cuối: {{ lastEdit }}</p>
        <div v-if="syncWeb" class="pcf__run">
          <span>Lần chạy gần nhất: <b>{{ lastRun }}</b><template v-if="sync.data.value?.data.config.last_note"> — {{ sync.data.value.data.config.last_note }}</template></span>
          <span class="pcf__btns">
            <Button v-if="view?.editable && !editing && !locked" type="button" variant="outline" @click="startEdit"><Pencil :size="14" /> Sửa</Button>
            <NuxtLink :to="{ path: '/partner/projects/tools/api-test', query: { project: projectId } }" class="pcf__test">Xem trước (không ghi)</NuxtLink>
            <Button v-if="cfg.sync.enabled" type="button" variant="outline" :disabled="pulling || uat || sync.data.value?.data.running" @click="pull"><Download :size="14" /> Kéo đơn ngay</Button>
          </span>
          <span v-if="pullLine" class="pcf__wide pcf__result">{{ pullLine }}</span>
          <span v-if="uat && cfg.sync.enabled" class="pcf__wide pcf__hint">UAT không gọi API đối tác: Kéo đơn ngay và Xem trước chỉ chạy trên Prod.</span>
        </div>
        <div v-else class="pcf__run">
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
.pcf__form { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 24px; }
.pcf__static { margin: 0; padding: 7px 0; font-size: .92rem; }
.pcf__hint { margin: 4px 0 0; font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pcf__warn { margin: 4px 0 0; font-size: .82rem; font-weight: 600; color: #dc2626; }
.pcf__uat { grid-column: 1 / -1; margin: 0; padding: 8px 12px; border-radius: 10px; background: color-mix(in srgb, #b45309 10%, transparent); font-size: .86rem; }
.pcf__date { display: flex; gap: 8px; align-items: center; }
.pcf__link { border: 0; padding: 0; background: none; font-weight: 600; color: var(--hub-accent, #6d4aff); cursor: pointer; white-space: nowrap; }
.pcf__actions { display: flex; gap: 8px; }
.pcf__btns { display: inline-flex; flex-wrap: wrap; gap: 10px; align-items: center; margin-left: auto; }
.pcf__btns .pcf__test { margin-left: 0; }
.pcf__result { flex-basis: 100%; font-weight: 600; }
@media (max-width: 720px) { .pcf__dl, .pcf__form { grid-template-columns: minmax(0, 1fr); } }
</style>
