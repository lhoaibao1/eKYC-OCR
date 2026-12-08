<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Check, Copy, Plus, RefreshCw, Save, Trash2, Webhook } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { parseLink } from "~/lib/affiliate/partnerLink"

// Postback setup on the project page (owner, 2026-10-01): the partner's macro for each field we need, the link to
// hand them (built from those macros), how their status values read here, and what actually arrived.
const props = defineProps<{ projectId: string; campaign: Record<string, unknown> }>()
const client = useQueryClient()
const cid = computed(() => String(props.campaign.id))

type PostbackParameter = { name: string; macro: string }
type MacroCatalog = {
  name: string; source: string; note?: string; macros: { name: string; macro: string; description: string }[]
  suggest?: { fields: Record<string, string>; status: Record<string, string>; link_param?: string }
}
// One macro list per partner; the project's Advertiser picks the default.
const sources = [
  { value: "accesstrade", label: "ACCESSTRADE" },
  { value: "dinos", label: "Dinos" },
  { value: "permate", label: "Permate" },
]
const names = useNetworkNames()
const source = ref("accesstrade")
const statusLabel = (v: string) => ({ pending: "Chờ duyệt", approved: "Đã duyệt", rejected: "Từ chối", hold: "Tạm giữ", cancelled: "Hủy" } as Record<string, string>)[v] ?? v
watch(() => names.advertiserForProject(props.projectId), (adv) => {
  const a = String(adv || "").toLowerCase()
  const hit = sources.find((x) => a.includes(x.value))
  if (hit) source.value = hit.value
}, { immediate: true })
const catalog = useQuery({
  queryKey: computed(() => ["/api/v1/postback-templates", source.value]),
  queryFn: () => api<{ data: MacroCatalog }>(`/api/v1/postback-templates/${source.value}`),
})
// Fill the core fields and status values with the partner's suggested macros (draft until saved).
function applySuggest() {
  const sg = catalog.data.value?.data.suggest
  if (!sg) return
  macros.value = { ...macros.value, ...sg.fields }
  toast({ tone: "success", title: "Đã điền gợi ý — kiểm tra rồi bấm Lưu cấu hình postback" })
}
async function copyMacro(macro: string) {
  try {
    await navigator.clipboard.writeText(macro)
    toast({ tone: "success", title: `Đã sao chép ${macro}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không sao chép được macro") })
  }
}

const core = [
  { key: "click_id", label: "Mã click", hint: "Giá trị mình gửi sang qua link, đối tác trả lại", need: true },
  { key: "external_order_id", label: "Mã đơn / mã lead", hint: "transaction_id, order_id, lead_id…", need: true },
  { key: "status", label: "Trạng thái", hint: "pending, approved, rejected…", need: true },
  { key: "sale_amount", label: "Giá trị đơn", hint: "Bỏ trống nếu là lead (tính 0)", need: false },
  { key: "advertiser_payout", label: "Hoa hồng đối tác trả", hint: "Nếu đối tác gửi kèm; trống thì tính theo cấu hình", need: false },
]

const integ = useQuery({
  queryKey: computed(() => ["/api/v1/projects", props.projectId, "integration"]),
  queryFn: () => api<{ data: { fields: Record<string, string>; status: Record<string, string>; parameters: PostbackParameter[]; partner?: string; partner_label?: string; builtin_status?: Record<string, string> | null; file?: string } }>(`/api/v1/projects/${props.projectId}/integration`),
})
// With a config file (owner, 2026-10-02) the partner's postback fields are the file's: shown here, not edited.
const fileMode = computed(() => Boolean(integ.data.value?.data.file))
const { locked } = useAdminCatalog() // Admin owns the postback setup (owner, 2026-12-08): read-only here
const ro = computed(() => fileMode.value || locked.value)
const link = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", cid.value, "postback-link"]),
  queryFn: () => api<{ data: { token: string; base: string } }>(`/api/v1/campaigns/${cid.value}/postback-link`),
})
const leadMap = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", cid.value, "field-map"]),
  queryFn: () => api<{ data: { map: Record<string, string> } }>(`/api/v1/campaigns/${cid.value}/field-map`),
})
const events = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", cid.value, "postbacks"]),
  queryFn: () => api<{ data: { id: string; result: string; error: string; raw: string; created_at: string }[] }>(`/api/v1/campaigns/${cid.value}/postbacks`),
})

// The click parameter the partner link already carries (e.g. aff_sub={click_id}) is the natural macro name.
const clickParam = computed(() => parseLink(String(props.campaign.destination_url ?? "")).params.find((p) => p.value === "click_id")?.name || "")
const macros = ref<Record<string, string>>({})
const parameters = ref<PostbackParameter[]>([])
const savedFields = ref<Record<string, string>>({})
const statusRows = ref<{ from: string; to: string }[]>([])
const withLead = ref(true)
let original = ""
watch(() => integ.data.value?.data, (d) => {
  if (!d) return
  const m: Record<string, string> = {}
  for (const c of core) m[c.key] = d.fields[c.key] ? `{${d.fields[c.key]}}` : ""
  if (!m.click_id && clickParam.value) m.click_id = `{${clickParam.value}}`
  savedFields.value = { ...d.fields }
  parameters.value = (d.parameters ?? []).map((p) => ({ ...p }))
  macros.value = m
  statusRows.value = Object.entries(d.status).map(([from, to]) => ({ from, to }))
  original = JSON.stringify([macros.value, statusRows.value, parameters.value])
}, { immediate: true })
const dirty = computed(() => JSON.stringify([macros.value, statusRows.value, parameters.value]) !== original)
const bare = (m: string) => m.trim().replace(/^[{[%$<(]+|[}\]%>)]+$/g, "")

function addParameter(name = "", macro = "") {
  if (name && parameters.value.some((p) => p.name.trim() === name)) return
  parameters.value.push({ name, macro })
}
function addCatalog() {
  for (const m of catalog.data.value?.data.macros ?? []) addParameter(m.name, m.macro)
}
const parameterError = computed(() => {
  const seen = new Set<string>()
  for (const p of parameters.value) {
    const name = p.name.trim(), macro = p.macro.trim()
    if (!name && !macro) continue
    if (!/^[a-zA-Z][a-zA-Z0-9_.-]{0,63}$/.test(name)) return "Tên tham số phải bắt đầu bằng chữ, chỉ gồm chữ, số, dấu chấm, gạch ngang hoặc gạch dưới."
    if (seen.has(name)) return `Trùng tên tham số: ${name}`
    if (!macro || macro.length > 120 || /[&?#=\r\n]/.test(macro)) return `Điền macro hợp lệ cho ${name}.`
    seen.add(name)
  }
  return parameters.value.length > 64 ? "Tối đa 64 tham số bổ sung." : ""
})
const postbackUrl = computed(() => {
  const d = link.data.value?.data
  if (!d?.token) return ""
  const parts = new Map<string, string>()
  for (const c of core) if (macros.value[c.key]?.trim()) parts.set(c.key, macros.value[c.key]!.trim())
  for (const p of parameters.value) if (p.name.trim() && p.macro.trim() && !parts.has(p.name.trim())) parts.set(p.name.trim(), p.macro.trim())
  if (withLead.value) for (const m of Object.values(leadMap.data.value?.data.map ?? {}).filter(Boolean)) if (!parts.has(m)) parts.set(m, `{${m}}`)
  const query = [...parts].map(([name, macro]) => `${encodeURIComponent(name)}=${macro}`).join("&")
  return `${d.base}/api/v1/postbacks/${d.token}${query ? `?${query}` : ""}`
})

// A field the partner sends as a fixed or composed parameter (Permate: external_order_id={click_uuid}_{event_id},
// status=pending) counts as set.
const missing = computed(() => core.filter((c) => c.need && !macros.value[c.key]?.trim() && !parameters.value.some((p) => p.name.trim() === c.key && p.macro.trim())).map((c) => c.label))

const saving = ref(false)
async function save() {
  if (parameterError.value) return
  saving.value = true
  try {
    const fields: Record<string, string> = { ...savedFields.value }
    for (const c of core) delete fields[c.key]
    for (const c of core) if (bare(macros.value[c.key] ?? "")) fields[c.key] = bare(macros.value[c.key]!)
    const status: Record<string, string> = {}
    for (const r of statusRows.value) if (r.from.trim() && r.to) status[r.from.trim().toLowerCase()] = r.to
    await api(`/api/v1/projects/${props.projectId}/integration`, { method: "PUT", body: { fields, status, parameters: parameters.value.filter((p) => p.name.trim() || p.macro.trim()) } })
    await client.invalidateQueries({ queryKey: ["/api/v1/projects", props.projectId, "integration"] })
    toast({ tone: "success", title: "Đã lưu cấu hình postback" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
const rotating = ref(false)
async function rotate() {
  if (!(await askConfirm({ kind: "key", title: "Tạo link postback mới? Link cũ (nếu đã gửi đối tác) sẽ ngừng nhận đơn ngay.", ok: "Tạo link mới" }))) return
  rotating.value = true
  try {
    await api(`/api/v1/campaigns/${cid.value}/token`, { method: "POST", body: {} })
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns", cid.value, "postback-link"] })
    toast({ tone: "success", title: "Đã tạo link postback mới" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tạo được link") })
  } finally {
    rotating.value = false
  }
}
const copied = ref(false)
async function copy() {
  await navigator.clipboard.writeText(postbackUrl.value)
  copied.value = true
  setTimeout(() => (copied.value = false), 1500)
}
const when = (v: string) => (v ? new Intl.DateTimeFormat("vi-VN", { dateStyle: "short", timeStyle: "medium" }).format(new Date(v)) : "")
const resultLabel: Record<string, string> = { accepted: "Đã nhận", rejected: "Từ chối", conflict: "Xung đột" }
</script>
<template>
  <div class="pbs">
    <section class="nova-card pbs__card">
      <header class="pbs__head">
        <span class="pbs__icon"><Webhook :size="20" /></span>
        <div>
          <h2>Macro postback của đối tác</h2>
          <p v-if="fileMode">Theo file cấu hình <code>{{ integ.data.value?.data.file }}</code> (viết theo tài liệu đối tác), không sửa trên web. Link postback bên dưới ghép theo file.</p>
          <p v-else>Ghi macro đúng như tài liệu đối tác (vd. <code>{transaction_id}</code>, <code>[click_id]</code>, <code>%status%</code>). Link postback bên dưới tự ghép theo.</p>
        </div>
      </header>
      <details v-if="!ro" class="pbs__catalog">
        <summary>Thư viện macro đối tác<span v-if="catalog.data.value"> — {{ catalog.data.value.data.name }} ({{ catalog.data.value.data.macros.length }} macro)</span></summary>
        <div class="pbs__lib-bar">
          <div class="pbs__sources" role="tablist">
            <button v-for="x in sources" :key="x.value" type="button" role="tab" :aria-selected="source === x.value" @click="source = x.value">{{ x.label }}</button>
          </div>
          <button v-if="catalog.data.value?.data.suggest" type="button" class="pbs__add" @click="applySuggest"><Webhook :size="14" /> Điền gợi ý vào các ô chính</button>
          <button type="button" class="pbs__add" :disabled="!catalog.data.value || saving" @click="addCatalog"><Plus :size="14" /> Thêm cả bộ {{ catalog.data.value?.data.macros.length ?? "" }} macro</button>
        </div>
        <p v-if="catalog.data.value?.data.note" class="pbs__muted">{{ catalog.data.value.data.note }}</p>
        <p v-else class="pbs__muted">Bấm “Thêm” để đưa từng macro vào postback, hoặc thêm cả bộ.</p>
        <template v-if="catalog.isPending.value"></template>
        <p v-else-if="catalog.isError.value" class="pbs__warn">{{ errorMessage(catalog.error.value, "Không tải được thư viện macro") }}</p>
        <table v-else class="pbs__macro-table">
          <thead><tr><th>Tham số</th><th>Mô tả</th><th /></tr></thead>
          <tbody><tr v-for="m in catalog.data.value?.data.macros ?? []" :key="m.name"><td><button type="button" :aria-label="`Sao chép ${m.macro}`" @click="copyMacro(m.macro)"><code>{{ m.macro }}</code><Copy :size="12" /></button></td><td>{{ m.description }}</td><td><button type="button" :aria-label="`Thêm ${m.macro} vào postback`" :disabled="parameters.some((p) => p.name.trim() === m.name)" @click="addParameter(m.name, m.macro)"><Plus :size="14" /> {{ parameters.some((p) => p.name.trim() === m.name) ? "Đã thêm" : "Thêm" }}</button></td></tr></tbody>
        </table>
      </details>
      <div class="pbs__grid">
        <label v-for="c in core" :key="c.key" class="pbs__row">
          <span class="pbs__field"><span>{{ c.label }}<b v-if="c.need">*</b></span><small>{{ c.hint }}</small></span>
          <code class="pbs__ours">{{ c.key }}</code>
          <input v-model="macros[c.key]" class="pbs__input" spellcheck="false" :readonly="ro" :placeholder="c.key === 'click_id' && clickParam ? `{${clickParam}}` : '{macro}'" />
        </label>
      </div>
      <section class="pbs__extra">
        <header class="pbs__head pbs__head--row"><h3>Tham số bổ sung</h3><button v-if="!ro" type="button" class="pbs__add" :disabled="parameters.length >= 64 || saving" @click="addParameter()"><Plus :size="14" /> Thêm tham số</button></header>
        <p v-if="!ro" class="pbs__muted">Thêm trường đối tác trả về để đưa vào link và gán sang cột báo cáo. Ví dụ <code>order_id</code> = <code>{order_id}</code>. Trường trùng tên được ghép một lần, ưu tiên trường hệ thống phía trên.</p>
        <p v-if="!parameters.length" class="pbs__muted">{{ fileMode ? "File cấu hình không có tham số bổ sung." : "Chưa có tham số bổ sung. Thêm thủ công hoặc chọn từ thư viện ACCESSTRADE." }}</p>
        <div v-for="(p, i) in parameters" :key="i" class="pbs__parameter">
          <input v-model="p.name" class="pbs__input" :readonly="ro" :aria-label="`Tên tham số ${i + 1}`" spellcheck="false" placeholder="Tên tham số, vd. order_id" />
          <span>=</span>
          <input v-model="p.macro" class="pbs__input" :readonly="ro" :aria-label="`Macro tham số ${i + 1}`" spellcheck="false" placeholder="{macro}" />
          <button v-if="!ro" type="button" class="pbs__x" :aria-label="`Xóa tham số ${p.name || i + 1}`" @click="parameters.splice(i, 1)"><Trash2 :size="15" /></button>
        </div>
        <p v-if="parameterError" class="pbs__warn" role="alert">{{ parameterError }}</p>
      </section>
      <label class="pbs__check"><input v-model="withLead" type="checkbox" /> Kèm macro các cột báo cáo{{ fileMode ? " trong file" : " đã gán ở “Macro → trường báo cáo”" }} ({{ Object.values(leadMap.data.value?.data.map ?? {}).filter(Boolean).length }} trường)</label>
    </section>

    <section class="nova-card pbs__card">
      <header class="pbs__head pbs__head--row">
        <h2>Link postback gửi đối tác</h2>
        <button v-if="!locked" type="button" class="pbs__ghost" :disabled="rotating" @click="rotate"><RefreshCw :size="14" /> {{ link.data.value?.data.token ? "Tạo link mới" : "Tạo link postback" }}</button>
      </header>
      <template v-if="link.isPending.value"></template>
      <p v-else-if="!link.data.value?.data.token" class="pbs__muted">Chiến dịch này tạo trước khi hệ thống lưu được link, hoặc chưa có link. Bấm “Tạo link postback” để có link mới (link cũ, nếu đã gửi đối tác, sẽ ngừng).</p>
      <template v-else>
        <div class="pbs__url"><code>{{ postbackUrl }}</code><button type="button" title="Sao chép" @click="copy"><Check v-if="copied" :size="15" /><Copy v-else :size="15" /></button></div>
        <p v-if="missing.length && fileMode" class="pbs__warn">File cấu hình chưa có macro cho {{ missing.join(", ") }}.</p>
        <p v-else-if="missing.length" class="pbs__warn">Link chưa đủ: điền macro cho {{ missing.join(", ") }} ở khung “Macro postback của đối tác” phía trên (theo tài liệu đối tác, vd. <code>{transaction_id}</code>, <code>{status}</code>), rồi bấm “Lưu cấu hình postback”.</p>
        <p class="pbs__muted">GET hoặc POST đều được. Đối tác gửi tham số theo tên riêng của họ (không dùng link trên) cũng nhận, nhờ phần macro đã lưu.</p>
      </template>
    </section>

    <section class="nova-card pbs__card">
      <p class="pbs__muted">Trạng thái đối tác gửi trong postback được map ở tab <b>Trạng thái</b> của dự án (dùng chung với Đồng bộ API).</p>
    </section>

    <div v-if="!ro" class="pbs__save"><Button type="button" :disabled="!dirty || saving || Boolean(parameterError)" @click="save"><Save :size="15" /> {{ "Lưu cấu hình postback" }}</Button></div>

    <section class="nova-card pbs__card">
      <header class="pbs__head pbs__head--row"><h2>Postback nhận gần đây</h2><NuxtLink :to="{ path: '/partner/projects/tools/postback-test', query: { campaign: cid } }" class="pbs__link">Thử postback</NuxtLink></header>
      <p v-if="!(events.data.value?.data ?? []).length" class="pbs__muted">Chưa nhận postback nào.</p>
      <ul v-else class="pbs__events">
        <li v-for="e in (events.data.value?.data ?? []).slice(0, 15)" :key="e.id" :class="e.result">
          <span class="pbs__badge">{{ resultLabel[e.result] ?? e.result }}</span>
          <small>{{ when(e.created_at) }}</small>
          <code>{{ e.raw }}</code>
          <em v-if="e.error">{{ e.error }}</em>
        </li>
      </ul>
    </section>
  </div>
</template>
<style scoped>
.pbs { display: grid; gap: 14px; }
.pbs :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.pbs__card { display: grid; gap: 12px; }
.pbs__head { display: flex; gap: 12px; align-items: flex-start; }
.pbs__head--row { justify-content: space-between; align-items: center; }
.pbs__head h2 { margin: 0; font-size: 1.05rem; font-weight: 600; color: inherit; }
.pbs__head p { margin: 4px 0 0; font-size: .85rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pbs code { padding: 1px 5px; border-radius: 5px; background: color-mix(in srgb, currentColor 7%, transparent); font-size: .8rem; }
.pbs__icon { flex: none; display: grid; place-items: center; width: 40px; height: 40px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); }
.pbs__catalog { padding: 12px; border: 1px solid var(--color-border-default); border-radius: 10px; }
.pbs__lib-bar { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-top: 10px; }
.pbs__sources { display: inline-flex; gap: 2px; padding: 3px; border-radius: 999px; background: color-mix(in srgb, currentColor 6%, transparent); }
.pbs__sources button { padding: 5px 12px; border: 0; border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .84rem; cursor: pointer; }
.pbs__sources button[aria-selected="true"] { background: var(--hub-accent, #6d4aff); color: #fff !important; font-weight: 600; }
.pbs__catalog summary { cursor: pointer; font-size: .9rem; font-weight: 600; }
.pbs__catalog > p { margin-top: 10px; }
.pbs__macro-table { width: 100%; margin-top: 12px; border-collapse: collapse; font-size: .84rem; }
.pbs__macro-table th, .pbs__macro-table td { text-align: left; vertical-align: top; padding: 8px; border-bottom: 1px solid var(--color-border-default); }
.pbs__macro-table button { display: inline-flex; align-items: center; gap: 6px; border: 0; padding: 0; background: transparent; color: inherit; cursor: pointer; }
.pbs__macro-table code { white-space: nowrap; }
.pbs__grid { display: grid; gap: 4px; }
.pbs__row { display: grid; grid-template-columns: minmax(0, 1.3fr) 150px minmax(0, 1fr); gap: 10px; align-items: center; padding: 6px 0; border-bottom: 1px dashed var(--color-border-default); }
.pbs__field { display: grid; font-size: .9rem; font-weight: 500; }
.pbs__field b { color: #dc2626; margin-left: 2px; }
.pbs__field small { font-weight: 400; font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pbs__ours { justify-self: start; }
.pbs__input { width: 100%; height: 36px; padding: 0 10px; border: 1px solid var(--color-border-default); border-radius: 8px; background: transparent; color: inherit; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .85rem; }
.pbs__input:focus { outline: 2px solid color-mix(in srgb, var(--hub-accent, #6d4aff) 35%, transparent); border-color: var(--hub-accent, #6d4aff); }
.pbs__check { display: flex; gap: 8px; align-items: center; font-size: .86rem; cursor: pointer; }
.pbs__url { display: flex; gap: 8px; align-items: flex-start; padding: 12px; border: 1px solid var(--color-border-default); border-radius: 10px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 4%, transparent); }
.pbs__url code { flex: 1; padding: 0; background: none; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; word-break: break-all; font-size: .82rem; }
.pbs__url button { flex: none; display: inline-grid; place-items: center; width: 32px; height: 32px; border: 1px solid var(--color-border-default); border-radius: 8px; background: transparent; color: inherit; cursor: pointer; }
.pbs__muted { margin: 0; font-size: .85rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pbs__warn { margin: 0; font-size: .85rem; color: #b45309; }
.pbs__ghost, .pbs__add { display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .84rem; cursor: pointer; }
.pbs__add { justify-self: start; border-style: dashed; color: var(--hub-accent, #6d4aff); }
.pbs__extra { display: grid; gap: 10px; padding-top: 14px; border-top: 1px solid var(--color-border-default); }
.pbs__extra h3 { margin: 0; font-size: 1rem; font-weight: 600; }
.pbs__catalog > .pbs__add { margin-top: 12px; }
.pbs__macro-table button:disabled { opacity: .5; cursor: default; }
.pbs__parameter { display: grid; grid-template-columns: minmax(0, 1fr) 12px minmax(0, 1fr) 32px; gap: 8px; align-items: center; }
.pbs__builtin { display: flex; flex-wrap: wrap; gap: 6px; }
.pbs__chip { display: inline-flex; align-items: center; gap: 6px; padding: 4px 10px; border-radius: 999px; background: color-mix(in srgb, currentColor 5%, transparent); font-size: .84rem; }
.pbs__chip b { font-weight: 600; }
.st-approved { color: #15803d; } .st-rejected, .st-cancelled { color: #dc2626; } .st-hold { color: #b45309; } .st-pending { color: #2563eb; }
.pbs__status { display: grid; grid-template-columns: minmax(0, 1fr) 16px minmax(0, 1fr) 32px; gap: 8px; align-items: center; }
.pbs__x { display: inline-grid; place-items: center; width: 32px; height: 32px; border: 0; background: transparent; color: #dc2626; cursor: pointer; }
.pbs__save { display: flex; justify-content: flex-end; }
.pbs__link { color: var(--hub-accent, #6d4aff); font-size: .86rem; }
.pbs__events { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; }
.pbs__events li { display: grid; grid-template-columns: auto auto minmax(0, 1fr); gap: 4px 10px; align-items: center; padding: 8px 0; border-top: 1px solid var(--color-border-default); }
.pbs__events code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pbs__events em { grid-column: 1 / -1; font-style: normal; font-size: .8rem; color: #dc2626; }
.pbs__events small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .78rem; }
.pbs__badge { padding: 2px 8px; border-radius: 999px; font-size: .74rem; font-weight: 600; background: color-mix(in srgb, #dc2626 12%, transparent); color: #dc2626; }
.accepted .pbs__badge { background: color-mix(in srgb, #16a34a 14%, transparent); color: #15803d; }
@media (max-width: 720px) { .pbs__row { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } .pbs__ours { display: none; } }
</style>
