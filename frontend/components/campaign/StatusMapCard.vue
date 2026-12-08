<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ListChecks, Plus, RefreshCw, Save, Settings2, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { statusApplicationMessage, type StatusApplication } from "~/lib/statusApplication"
import { toast } from "~/stores/toast"

// Trạng thái (project tab, owner 2026-10-01): the one place mapping the partner's status values to the unit's order
// statuses (Cài đặt → Trạng thái đơn). Postback and API sync both read it.
const props = defineProps<{ projectId: string }>()
type Data = { group_field: string; map: Record<string, string>; seen: string[]; partner_label?: string; builtin?: Record<string, string> | null; file?: string; file_values?: { value: string; label?: string }[] }
const client = useQueryClient()
const key = computed(() => ["/api/v1/projects", props.projectId, "status-map"])
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Data }>(`/api/v1/projects/${props.projectId}/status-map`) })
const orderStatuses = useOrderStatuses()
const groupField = ref("")
const rows = ref<{ from: string; to: string }[]>([])
let original = ""
// With a config file (owner, 2026-10-02) the partner's values come from the file and are fixed here; the owner only
// picks the unit status for each. Values that arrived without being in the file stay listed too.
const fileMode = computed(() => Boolean(query.data.value?.data.file))
const fileLabels = computed(() => new Map((query.data.value?.data.file_values ?? []).map((v) => [v.value, v.label ?? ""])))
watch(() => query.data.value?.data, (d) => {
  if (!d) return
  groupField.value = d.group_field || ""
  if (d.file) {
    const keys = [...new Set([...(d.file_values ?? []).map((v) => v.value), ...Object.keys(d.map ?? {})])]
    rows.value = keys.map((from) => ({ from, to: d.map?.[from] ?? "" }))
  } else {
    rows.value = Object.entries(d.map ?? {}).map(([from, to]) => ({ from, to })).sort((a, b) => a.from.localeCompare(b.from))
  }
  original = JSON.stringify([groupField.value, rows.value])
}, { immediate: true })
const dirty = computed(() => JSON.stringify([groupField.value, rows.value]) !== original)

// Target options: only the unit's statuses. A value saved before (a bare money state) still shows, marked old.
const legacy: Record<string, string> = { pending: "Chờ xử lý", hold: "Tạm giữ", approved: "Đã đối soát", rejected: "Từ chối", cancelled: "Hủy" }
const options = computed(() => {
  const own = orderStatuses.list.value.map((s) => ({ value: s.key, label: s.label }))
  const old = [...new Set(rows.value.map((r) => r.to))].filter((v) => v in legacy && !own.some((o) => o.value === v)).map((v) => ({ value: v, label: `${legacy[v]} (cũ — chọn lại)` }))
  return [...own, ...old]
})
const builtin = computed(() => Object.entries(query.data.value?.data.builtin ?? {}))

// Partner values to pick from: what the partner API returns now, what postbacks carried, what is already mapped.
const fetched = ref<{ value: string; label: string; count: number }[]>([])
const fetching = ref(false)
async function fetchFromPartner() {
  fetching.value = true
  try {
    const sync = (await api<{ data: { config: Record<string, unknown> & { api?: Record<string, unknown> } } }>(`/api/v1/projects/${props.projectId}/sync`)).data.config
    const body = { ...sync, api: { ...(sync.api ?? {}), group_field: groupField.value } }
    const res = (await api<{ data: { rows: number; statuses: { value: string; label: string; count: number }[] } }>(`/api/v1/projects/${props.projectId}/sync/statuses`, { method: "POST", body })).data
    fetched.value = res.statuses
    const have = new Set(rows.value.map((r) => r.from.trim().toLowerCase()))
    rows.value = rows.value.filter((r) => r.from.trim())
    let added = 0
    for (const st of res.statuses) if (!have.has(st.value.toLowerCase())) { rows.value.push({ from: st.value, to: "" }); added++ }
    toast({ tone: "success", title: `Đọc ${res.rows} bản ghi: ${res.statuses.length} trạng thái, thêm ${added} dòng mới — chọn trạng thái bên mình rồi Lưu` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lấy được trạng thái từ đối tác (cần cấu hình Đồng bộ API trước)") })
  } finally {
    fetching.value = false
  }
}
const partnerValues = computed(() => {
  const counts = new Map(fetched.value.map((f) => [f.value, f]))
  const all = new Set([...fetched.value.map((f) => f.value), ...(query.data.value?.data.seen ?? []), ...rows.value.map((r) => r.from).filter(Boolean)])
  return [...all].sort().map((v) => ({ value: v, label: counts.get(v) ? `${v}${counts.get(v)!.label ? ` — ${counts.get(v)!.label}` : ""} (${counts.get(v)!.count})` : v }))
})
const unassigned = computed(() => rows.value.filter((r) => r.from.trim() && !r.to).length)

const application=ref<StatusApplication>()
const saving = ref(false)
async function save() {
  const map: Record<string, string> = {}
  for (const r of rows.value) {
    const k = r.from.trim()
    if (!k) continue
    if (!r.to && fileMode.value) continue // not mapped yet: arrives as pending, as before
    if (!r.to) return toast({ tone: "error", title: `Chọn trạng thái bên mình cho “${k}”` })
    if (k in map) return toast({ tone: "error", title: `Trùng trạng thái đối tác “${k}”` })
    map[k] = r.to
  }
  saving.value = true
  try {
    const result=await api<{data:{application:StatusApplication}}>(`/api/v1/projects/${props.projectId}/status-map`, { method: "PUT", body: { group_field: groupField.value.trim(), map } })
    await client.invalidateQueries({ queryKey: key.value })
    application.value=result.data.application
    await client.invalidateQueries({predicate:q=>['/api/v1/tenant/reconcile','/api/v1/conversions','/api/v1/leads'].includes(String(q.queryKey[0]))})
    toast({ tone: application.value?.failed||application.value?.blocked?'error':'success', title: statusApplicationMessage(application.value) })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}

const { locked } = useAdminCatalog() // Admin owns this setting (owner, 2026-12-08): read-only here
</script>
<template>
  <section class="nova-card smc">
    <header class="smc__head">
      <span class="smc__icon"><ListChecks :size="20" /></span>
      <div>
        <h2>Trạng thái đối tác → trạng thái bên mình</h2>
        <p>Một bảng cho dự án này, dùng chung cho Postback và Đồng bộ API. Trạng thái bên mình lấy từ <NuxtLink to="/setting/order-statuses" class="smc__a">Cài đặt → Trạng thái đơn</NuxtLink>.</p>
      </div>
    </header>

    <p v-if="application" class="smc__hint" role="status">{{statusApplicationMessage(application)}}<span v-for="detail in application.details" :key="detail" style="display:block">{{detail}}</span></p>
    <p v-if="fileMode" class="smc__hint">Danh sách trạng thái đối tác lấy từ file <code>{{ query.data.value?.data.file }}</code>{{ groupField ? ` (nhóm theo “${groupField}”)` : "" }}. Ở đây chỉ chọn trạng thái bên mình cho từng dòng; dòng để trống thì đơn về là “chờ xử lý”.</p>
    <div v-else class="smc__bar">
      <Button type="button" variant="outline" :disabled="fetching" @click="fetchFromPartner"><RefreshCw :size="14" /> {{ "Lấy danh sách trạng thái từ đối tác" }}</Button>
      <Field label="Trường nhóm (không bắt buộc)" class="smc__group">
        <Input v-model="groupField" placeholder="VD FE Credit: eligibility" spellcheck="false" />
      </Field>
    </div>
    <p v-if="groupField && !fileMode" class="smc__hint">Có nhóm: bảng đọc “nhóm · trạng thái” trước (vd. <code>ELIGIBLE · PL Disbursed</code>), rồi tới “nhóm” (vd. một dòng <code>INELIGIBLE</code>), rồi tới trạng thái.</p>
    <p v-if="builtin.length" class="smc__hint">{{ query.data.value?.data.partner_label }} đã có sẵn: <span v-for="[f, t] in builtin" :key="f" class="smc__chip"><code>{{ f }}</code>→{{ legacy[t] ?? t }}</span> — dòng nào anh thêm dưới đây sẽ thay cho mặc định.</p>

    <div class="smc__rows">
      <div class="smc__row smc__row--head"><span>Trạng thái đối tác</span><span /><span>Trạng thái bên mình</span><span /></div>
      <div v-for="(r, i) in rows" :key="i" class="smc__row" :class="{ 'is-empty': r.from && !r.to }">
        <span v-if="fileMode" class="smc__from"><code>{{ r.from }}</code><small v-if="fileLabels.get(r.from)">{{ fileLabels.get(r.from) }}</small><small v-else-if="!fileLabels.has(r.from)">đối tác gửi về, chưa có trong file</small></span>
        <select v-else v-model="r.from" class="smc__select" :disabled="locked">
          <option value="" disabled>Chọn trạng thái đối tác</option>
          <option v-for="o in partnerValues" :key="o.value" :value="o.value">{{ o.label }}</option>
        </select>
        <span class="smc__arrow">→</span>
        <select v-model="r.to" class="smc__select" :disabled="locked">
          <option value="" disabled>Chọn trạng thái bên mình</option>
          <option v-for="o in options" :key="o.value" :value="o.value">{{ o.label }}</option>
        </select>
        <button v-if="!fileMode && !locked" type="button" class="smc__x" title="Bỏ dòng" @click="rows.splice(i, 1)"><Trash2 :size="15" /></button>
        <span v-else />
      </div>
      <p v-if="!rows.length" class="smc__hint">Chưa có dòng nào. Bấm “Lấy danh sách trạng thái từ đối tác”.</p>
    </div>
    <footer class="smc__foot">
      <div class="smc__left">
        <button v-if="!fileMode && !locked" type="button" class="smc__add" @click="rows.push({ from: '', to: '' })"><Plus :size="14" /> Thêm dòng</button>
        <NuxtLink to="/setting/order-statuses" class="smc__a"><Settings2 :size="14" /> Sửa danh sách trạng thái bên mình</NuxtLink>
      </div>
      <span v-if="unassigned" class="smc__warn">{{ unassigned }} dòng chưa chọn{{ fileMode ? " (về là chờ xử lý)" : "" }}</span>
      <Button v-if="!locked" type="button" :disabled="!dirty || saving" @click="save"><Save :size="15" /> {{saving?"Đang lưu và áp dụng…":"Lưu"}}</Button>
    </footer>
  </section>
</template>
<style scoped>
.smc { display: grid; gap: 12px; }
.smc :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.smc__head { display: flex; gap: 12px; align-items: flex-start; }
.smc__head h2 { margin: 0; font-size: 1.05rem; font-weight: 600; color: inherit; }
.smc__head p { margin: 4px 0 0; font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.smc__icon { flex: none; display: grid; place-items: center; width: 40px; height: 40px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); }
.smc__a { display: inline-flex; align-items: center; gap: 5px; color: var(--hub-accent, #6d4aff); font-size: .86rem; }
.smc__bar { display: flex; flex-wrap: wrap; gap: 12px; align-items: flex-end; }
.smc__group { min-width: 260px; }
.smc__from { display: grid; gap: 2px; min-width: 0; }
.smc__from code { font-size: .86rem; word-break: break-word; }
.smc__from small { font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); }
.smc__hint { margin: 0; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); line-height: 1.6; }
.smc__hint code, .smc__chip code { padding: 1px 5px; border-radius: 5px; background: color-mix(in srgb, currentColor 7%, transparent); }
.smc__chip { display: inline-flex; gap: 3px; margin-right: 8px; }
.smc__rows { display: grid; gap: 8px; }
.smc__row { display: grid; grid-template-columns: minmax(0, 1.2fr) 18px minmax(0, 1fr) 32px; gap: 8px; align-items: center; }
.smc__row--head { font-size: .76rem; font-weight: 600; text-transform: uppercase; letter-spacing: .03em; color: var(--hub-muted, var(--color-body-subtle)); }
.smc__row.is-empty .smc__select:last-of-type { border-color: #d97706; }
.smc__select { width: 100%; height: 40px; padding: 0 12px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .9rem; }
.smc__arrow { text-align: center; color: var(--hub-muted, #9ca3af); }
.smc__x { display: inline-grid; place-items: center; width: 32px; height: 32px; border: 0; background: transparent; color: #dc2626; cursor: pointer; }
.smc__foot { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 10px; }
.smc__left { display: flex; gap: 14px; align-items: center; flex-wrap: wrap; }
.smc__add { display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border: 1px dashed var(--color-border-default); border-radius: 999px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .86rem; cursor: pointer; }
.smc__warn { margin-left: auto; color: #b45309; font-size: .84rem; }
</style>
