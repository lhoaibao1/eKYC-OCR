<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Link2, Plus, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { buildLink, clickParamHints, linkValues, parseLink, sampleLink, type LinkParam } from "~/lib/affiliate/partnerLink"

// Create or edit a campaign in plain steps (owner, 2026-10-01). A project and its campaign are one thing to the
// owner: creating from scratch picks the Advertiser and makes both, then opens the project page, where postback,
// macros and report fields are set up. Opened from a project without a campaign, it adds the campaign to it.
const open = defineModel<boolean>("open", { default: false })
const props = defineProps<{ campaign?: Record<string, unknown> | null; projectId?: string }>()
const emit = defineEmits<{ saved: [id: string] }>()
const client = useQueryClient()
const editing = computed(() => Boolean(props.campaign?.id))

const projects = useQuery({ queryKey: ["/api/v1/projects"], queryFn: () => api<{ data: { id: string; name: string; advertiser_id: string; status: string }[] }>("/api/v1/projects") })
const advertisers = useQuery({ queryKey: ["/api/v1/advertisers"], queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/advertisers") })
const advertiserOptions = computed(() => (advertisers.data.value?.data ?? []).map((a) => ({ value: a.id, label: a.name })))
const newProject = computed(() => !editing.value && !props.projectId)
const projectOptions = computed(() => (projects.data.value?.data ?? []).filter((p) => p.status === "active" || p.id === form.project_id).map((p) => {
  const adv = advertisers.data.value?.data.find((a) => a.id === p.advertiser_id)?.name
  return { value: p.id, label: adv ? `${p.name} · ${adv}` : p.name }
}))

type Side = { model: "fixed" | "percent"; amount: string }
const form = reactive({
  project_id: "", advertiser_id: "", name: "", code: "", status: "active", eligibility: "open",
  partner: "", params: [] as LinkParam[], utm: true,
  adv: { model: "fixed", amount: "" } as Side, pub: { model: "fixed", amount: "" } as Side,
  starts: "", ends: "", cap: "",
})
const advanced = ref(false) // a tier / group spec typed elsewhere stays as it is
let original = ""

function sideFrom(raw: unknown): Side | null {
  const s = raw as { model?: string; fixed_minor?: number; rate_bps?: number; groups?: object; fixed_groups?: object } | undefined
  if (!s || (s.model !== "fixed" && s.model !== "percent")) return null
  if ((s.groups && Object.keys(s.groups).length) || (s.fixed_groups && Object.keys(s.fixed_groups).length)) return null
  return s.model === "fixed" ? { model: "fixed", amount: String(s.fixed_minor ?? 0) } : { model: "percent", amount: String((s.rate_bps ?? 0) / 100) }
}
const day = (v: unknown) => (typeof v === "string" && v ? v.slice(0, 10) : "")
function reset() {
  const c = props.campaign
  if (c?.id) {
    const link = parseLink(String(c.destination_url ?? ""))
    const commission = c.commission as { advertiser?: unknown; publisher?: unknown } | undefined
    const a = sideFrom(commission?.advertiser), p = sideFrom(commission?.publisher)
    advanced.value = !a
    Object.assign(form, {
      project_id: String(c.project_id ?? ""), name: String(c.name ?? ""), code: String(c.slug ?? ""), status: String(c.status ?? "active"), eligibility: String(c.eligibility ?? "open"),
      partner: link.partner, params: link.params, utm: link.utm,
      adv: a ?? { model: "fixed", amount: "" }, pub: p ?? { model: "fixed", amount: "" },
      starts: day(c.starts_at), ends: day(c.ends_at), cap: c.conversion_cap ? String(c.conversion_cap) : "",
    })
  } else {
    advanced.value = false
    Object.assign(form, {
      project_id: props.projectId || "", advertiser_id: "", name: "", code: "", status: "active", eligibility: "open", partner: "", params: [{ name: "aff_sub", value: "click_id" }], utm: true,
      adv: { model: "fixed", amount: "" }, pub: { model: "fixed", amount: "" }, starts: "", ends: "", cap: "",
    })
  }
  original = JSON.stringify(form)
}
watch(open, (v) => { if (v) reset() }, { immediate: true })
const dirty = computed(() => JSON.stringify(form) !== original)

const template = computed(() => buildLink(form.partner, form.params, form.utm))
const sample = computed(() => (template.value ? sampleLink(template.value) : ""))
const linkOk = computed(() => /^https?:\/\/[^\s]+$/i.test(form.partner.trim()))
const clickParam = computed(() => form.params.find((p) => p.value === "click_id" && p.name.trim())?.name.trim() || "")
function addParam() {
  const used = new Set(form.params.map((p) => p.value))
  form.params.push({ name: "", value: linkValues.find((v) => !used.has(v.value))?.value || "sub1" })
}

const money = new Intl.NumberFormat("vi-VN")
// "150.000" → 150000 đồng; "7,5" → 7.5 %.
function amountOf(s: Side) {
  const raw = String(s.amount).trim()
  return s.model === "fixed" ? Number(raw.replace(/[.,\s]/g, "")) || 0 : Number(raw.replace(",", ".")) || 0
}
function sideSpec(s: Side) {
  return s.model === "percent" ? { model: "percent", rate_bps: Math.round(amountOf(s) * 100) } : { model: "fixed", fixed_minor: Math.round(amountOf(s)) }
}
const margin = computed(() => {
  if (form.adv.model !== form.pub.model || (!form.adv.amount && !form.pub.amount)) return ""
  const d = amountOf(form.adv) - amountOf(form.pub)
  return form.adv.model === "fixed" ? `${money.format(d)} đ / đơn` : `${money.format(d)} % giá trị đơn`
})
const marginBad = computed(() => margin.value.startsWith("-"))

// The campaign's own code (owner, 2026-10-02): typed when it is created, used in its address instead of the system
// id. Upper case letters without accents, digits, - and _.
const codeRe = /^[A-Z0-9](?:[A-Z0-9_-]{0,38}[A-Z0-9])?$/
const cleanCode = (v: string) => v.normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/đ/gi, "D").toUpperCase().replace(/\s+/g, "-").replace(/[^A-Z0-9_-]/g, "").slice(0, 40)
const codeOk = computed(() => codeRe.test(form.code))
watch(() => form.code, (v) => { const c = cleanCode(v); if (c !== v) form.code = c })
const iso = (d: string, end = false) => (d ? new Date(`${d}T${end ? "23:59:59" : "00:00:00"}+07:00`).toISOString().replace(/\.\d{3}Z$/, "Z") : null)

const saving = ref(false)
async function save() {
  if (newProject.value ? !form.advertiser_id : !form.project_id) return toast({ tone: "error", title: newProject.value ? "Chọn Advertiser" : "Chọn dự án" })
  if (!form.name.trim()) return toast({ tone: "error", title: "Nhập tên chiến dịch" })
  if (!codeOk.value) return toast({ tone: "error", title: "Nhập mã chiến dịch", description: "Chữ không dấu, số, - hoặc _, vd. TINVAY, FE-DEEPLINK." })
  // A taken code is refused before anything is created (a new project would otherwise be left without its campaign).
  const owner = await api<{ data: { id: string } }>(`/api/v1/campaigns/code/${encodeURIComponent(form.code)}`).then((r) => r.data.id).catch(() => "")
  if (owner && owner !== String(props.campaign?.id ?? "")) return toast({ tone: "error", title: `Mã ${form.code} đã có`, description: "Chọn mã khác." })
  if (!linkOk.value) return toast({ tone: "error", title: "Dán link đối tác bắt đầu bằng http:// hoặc https://" })
  if (!advanced.value && !form.adv.amount) return toast({ tone: "error", title: "Nhập phí dịch vụ đối tác trả mình" })
  saving.value = true
  try {
    const c = props.campaign
    // Only the fee the partner pays is required (owner, 2026-10-01); an empty Publisher side is 0 until set.
    const pubSide = form.pub.amount.trim() ? sideSpec(form.pub) : { model: "fixed", fixed_minor: 0 }
    const commission = advanced.value ? c?.commission : { advertiser: sideSpec(form.adv), publisher: pubSide }
    let projectId = form.project_id
    if (newProject.value) {
      const p = await api<{ data: { id: string } }>("/api/v1/projects", { method: "POST", body: { advertiser_id: form.advertiser_id, name: form.name.trim() } })
      projectId = p.data.id
      form.project_id = projectId
      await client.invalidateQueries({ queryKey: ["/api/v1/projects"] })
    }
    const body = {
      project_id: projectId, name: form.name.trim(), slug: form.code,
      status: form.status, eligibility: form.eligibility, destination_url: template.value, commission,
      starts_at: iso(form.starts), ends_at: iso(form.ends, true), conversion_cap: Number(form.cap) || 0,
      content: editing.value ? String(c?.content ?? "") : "",
    }
    if (editing.value) {
      await api(`/api/v1/campaigns/${c!.id}`, { method: "PUT", body })
      await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
      toast({ tone: "success", title: "Đã lưu cài đặt chiến dịch" })
      original = JSON.stringify(form)
      open.value = false
      emit("saved", String(c!.id))
    } else {
      const res = await api<{ data: { id: string; postback_token: string } }>("/api/v1/campaigns", { method: "POST", body })
      await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
      toast({ tone: "success", title: "Đã tạo — tiếp theo: cấu hình postback cho đối tác" })
      original = JSON.stringify(form)
      open.value = false
      emit("saved", res.data.id)
      await navigateTo({ path: `/partner/projects/${encodeURIComponent(form.code)}`, query: { tab: "postback" } })
    }
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được chiến dịch") })
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <FormDialog v-model:open="open" :title="editing ? 'Cài đặt chiến dịch' : newProject ? 'Tạo dự án / chiến dịch' : 'Tạo chiến dịch cho dự án'" :dirty="dirty" size="lg">
    <template #trigger><slot name="trigger" /></template>

    <form class="csd" @submit.prevent="save">
      <section class="csd__step">
        <h3><span>1</span> Thông tin chung</h3>
        <div class="csd__grid">
          <Field v-if="newProject" label="Advertiser (đối tác)">
            <Combobox v-model="form.advertiser_id" :options="advertiserOptions" placeholder="Chọn Advertiser" />
            <small v-if="advertisers.isSuccess.value && !advertiserOptions.length" class="csd__hint">Chưa có Advertiser. <NuxtLink to="/partner/advertisers" class="csd__a">Thêm Advertiser</NuxtLink> trước.</small>
          </Field>
          <Field v-else label="Dự án">
            <Combobox v-model="form.project_id" :options="projectOptions" placeholder="Chọn dự án" :disabled="editing" />
            <small v-if="projects.isSuccess.value && !projectOptions.length" class="csd__hint">Chưa có dự án. <NuxtLink to="/partner/projects" class="csd__a">Tạo dự án</NuxtLink> trước.</small>
          </Field>
          <Field label="Tên dự án / chiến dịch"><Input v-model="form.name" placeholder="VD: SFinance – Vay tiêu dùng" /></Field>
          <Field label="Mã chiến dịch *">
            <Input v-model="form.code" spellcheck="false" placeholder="VD: TINVAY" class="csd__mono" maxlength="40" />
            <small class="csd__hint">{{ editing ? "Đổi mã thì đường dẫn đổi theo; link đã lưu theo mã cũ không mở được nữa." : "Dùng trên đường dẫn, vd. /campaigns/TINVAY. Chữ không dấu, số, - hoặc _." }}</small>
          </Field>
          <Field label="Trạng thái"><Select v-model="form.status" :options="[{ value: 'active', label: 'Đang chạy' }, { value: 'draft', label: 'Nháp (chưa hiện)' }, { value: 'paused', label: 'Tạm dừng' }, { value: 'ended', label: 'Đã kết thúc' }]" placeholder="" /></Field>
          <Field label="Publisher tham gia"><Select v-model="form.eligibility" :options="[{ value: 'open', label: 'Tự do — đăng ký là chạy' }, { value: 'approval', label: 'Cần duyệt — admin duyệt từng người' }]" placeholder="" /></Field>
        </div>
      </section>

      <section class="csd__step">
        <h3><span>2</span> Link đối tác &amp; tham số theo dõi</h3>
        <Field label="Link đối tác cấp">
          <Textarea v-model="form.partner" rows="2" spellcheck="false" placeholder="https://doitac.vn/landing?aff_id=123" class="csd__mono" />
        </Field>
        <div class="csd__params">
          <p class="csd__label">Gắn thêm vào link mỗi lần Publisher có click</p>
          <div v-for="(p, i) in form.params" :key="i" class="csd__param">
            <Input v-model="p.name" spellcheck="false" placeholder="tên tham số đối tác" class="csd__mono" />
            <span class="csd__eq">=</span>
            <Select v-model="p.value" :options="linkValues" placeholder="" />
            <button type="button" class="csd__x" title="Bỏ" @click="form.params.splice(i, 1)"><Trash2 :size="15" /></button>
          </div>
          <div class="csd__chips">
            <button type="button" class="csd__add" @click="addParam"><Plus :size="14" /> Thêm tham số</button>
            <span v-if="!clickParam" class="csd__warn">Chưa gắn mã click — đối tác báo đơn về sẽ không biết đơn của Publisher nào.</span>
            <template v-else>
              <small class="csd__hint">Tên hay dùng:</small>
              <button v-for="h in clickParamHints" :key="h" type="button" class="csd__chip" :class="{ on: clickParam === h }" @click="form.params.find((x) => x.value === 'click_id')!.name = h">{{ h }}</button>
            </template>
          </div>
          <label class="csd__check"><input v-model="form.utm" type="checkbox" /> Gắn UTM của từng link (utm_source, utm_medium, utm_campaign, utm_content, utm_term). UTM nào Publisher để trống thì không gửi.</label>
        </div>
        <div v-if="linkOk" class="csd__preview">
          <p><Link2 :size="14" /> Ví dụ link đối tác nhận được khi có người bấm (Publisher đặt utm_source=facebook, utm_medium=cpc):</p>
          <code>{{ sample }}</code>
        </div>
        <p class="csd__hint">Publisher không thấy link này. Họ lấy link rút gọn của hệ thống ở “Tạo link”, hệ thống ghi click rồi chuyển sang link trên. Sửa link ở đây thì mọi link Publisher đã tạo đổi theo.</p>
      </section>

      <section class="csd__step">
        <h3><span>3</span> Phí dịch vụ</h3>
        <p v-if="advanced" class="csd__hint">Chiến dịch đang dùng hoa hồng theo bậc / nhóm, được giữ nguyên khi lưu.</p>
        <div v-else class="csd__grid">
          <Field label="Phí dịch vụ nhận (đối tác trả mình) *">
            <div class="csd__money">
              <Input v-model="form.adv.amount" inputmode="decimal" :placeholder="form.adv.model === 'fixed' ? '150000' : '10'" />
              <Select v-model="form.adv.model" :options="[{ value: 'fixed', label: 'đ / đơn' }, { value: 'percent', label: '% giá trị đơn' }]" placeholder="" />
            </div>
          </Field>
          <Field label="Trả Publisher (không bắt buộc)">
            <div class="csd__money">
              <Input v-model="form.pub.amount" inputmode="decimal" :placeholder="form.pub.model === 'fixed' ? '100000' : '7'" />
              <Select v-model="form.pub.model" :options="[{ value: 'fixed', label: 'đ / đơn' }, { value: 'percent', label: '% giá trị đơn' }]" placeholder="" />
            </div>
          </Field>
        </div>
        <p v-if="!advanced" class="csd__hint">Đối tác trả theo nhiều mốc (theo doanh số hoặc số lượng CPS/CPA/CPL)? Nhập mức cơ bản ở đây, bảng mốc đặt ở tab <b>Doanh thu &amp; đối soát</b> của dự án. Phần trả Publisher để trống được, đặt sau.</p>
        <p v-if="!advanced && margin && form.pub.amount" class="csd__margin" :class="{ bad: marginBad }">Còn lại cho hệ thống: <b>{{ margin }}</b></p>
      </section>

      <section class="csd__step">
        <h3><span>4</span> Thời hạn <small>(không bắt buộc)</small></h3>
        <div class="csd__grid csd__grid--3">
          <Field label="Bắt đầu"><Input v-model="form.starts" type="date" /></Field>
          <Field label="Kết thúc"><Input v-model="form.ends" type="date" /></Field>
          <Field label="Giới hạn số đơn duyệt"><Input v-model="form.cap" inputmode="numeric" placeholder="Không giới hạn" /></Field>
        </div>
      </section>

      <div class="csd__foot">
        <span />
        <Button type="submit" :disabled="saving">{{ saving ? "Đang lưu…" : editing ? "Lưu cài đặt" : "Tạo & cấu hình postback" }}</Button>
      </div>
    </form>
  </FormDialog>
</template>
<style scoped>
.csd { display: grid; gap: 18px; }
.csd :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.csd__step { display: grid; gap: 10px; padding-bottom: 16px; border-bottom: 1px solid var(--color-border-default, #e5e7eb); }
.csd__step:last-of-type { border-bottom: 0; }
.csd__step h3 { display: flex; align-items: center; gap: 10px; margin: 0; font-size: 1rem; font-weight: 600; color: inherit; }
.csd__step h3 small { font-weight: 400; color: var(--hub-muted, #6b7280); font-size: .82rem; }
.csd__step h3 > span { display: inline-grid; place-items: center; width: 24px; height: 24px; border-radius: 50%; background: var(--hub-accent, #6d4aff); color: #fff; font-size: .8rem; }
.csd__grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.csd__grid--3 { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.csd__hint { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .82rem; line-height: 1.5; }
.csd__a { color: var(--hub-accent, #6d4aff); }
.csd__mono, .csd__mono :deep(input), .csd__mono :deep(textarea) { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .84rem; }
.csd__label { margin: 0; font-size: .86rem; font-weight: 500; }
.csd__params { display: grid; gap: 8px; }
.csd__param { display: grid; grid-template-columns: minmax(0, 1fr) 14px minmax(0, 1.2fr) 32px; gap: 8px; align-items: center; }
.csd__eq { text-align: center; color: var(--hub-muted, #9ca3af); }
.csd__x { display: inline-grid; place-items: center; width: 32px; height: 32px; border: 0; border-radius: 8px; background: transparent; color: #dc2626; cursor: pointer; }
.csd__chips { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.csd__add { display: inline-flex; align-items: center; gap: 5px; padding: 5px 12px; border: 1px dashed var(--color-border-default); border-radius: 999px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .84rem; cursor: pointer; }
.csd__chip { padding: 3px 9px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .76rem; cursor: pointer; }
.csd__chip.on { border-color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); }
.csd__warn { color: #b45309; font-size: .82rem; }
.csd__check { display: flex; align-items: flex-start; gap: 8px; font-size: .86rem; line-height: 1.45; cursor: pointer; }
.csd__check input { margin-top: 3px; }
.csd__preview { display: grid; gap: 6px; padding: 10px 12px; border-radius: 10px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent); }
.csd__preview p { margin: 0; font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle)); }
.csd__preview code, .csd__code code { font-size: .8rem; word-break: break-all; }
.csd__money { display: grid; grid-template-columns: minmax(0, 1fr) 150px; gap: 8px; }
.csd__margin { margin: 0; font-size: .88rem; color: #15803d; }
.csd__margin.bad { color: #dc2626; }
.csd__foot { display: flex; justify-content: space-between; align-items: center; gap: 10px; }
.csd__ghost { display: inline-flex; align-items: center; gap: 6px; padding: 7px 12px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .84rem; cursor: pointer; }
.csd__lead { margin: 0; font-size: .92rem; line-height: 1.55; }
.csd code { padding: 1px 5px; border-radius: 5px; background: color-mix(in srgb, currentColor 7%, transparent); }
.csd__code { display: flex; gap: 8px; align-items: flex-start; padding: 12px; border: 1px solid var(--color-border-default); border-radius: 10px; }
.csd__code code { flex: 1; background: none; padding: 0; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.csd__code button { flex: none; display: inline-grid; place-items: center; width: 32px; height: 32px; border: 1px solid var(--color-border-default); border-radius: 8px; background: transparent; color: inherit; cursor: pointer; }
.csd__list { margin: 0; padding-left: 18px; display: grid; gap: 6px; font-size: .86rem; line-height: 1.5; }
@media (max-width: 640px) { .csd__grid, .csd__grid--3 { grid-template-columns: minmax(0, 1fr); } .csd__money { grid-template-columns: minmax(0, 1fr) 120px; } }
</style>
