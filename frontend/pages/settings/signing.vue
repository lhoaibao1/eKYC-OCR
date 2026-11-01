<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { BadgeCheck, Download, FileSignature, KeyRound, ShieldAlert, ShieldCheck, Upload } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { downloadFile } from "~/lib/download"
import { errorMessage } from "~/lib/feedback"
import { formatStamp } from "~/lib/format/date"
import { toast } from "~/stores/toast"

// Hệ thống → Bản quyền & chữ ký số (owner, 2026-10-22: "license có chữ ký số bên t", HUB makes the key). 3RDVN's key,
// this system's license, licenses issued to other companies, and the documents HUB signed (checkable at /xac-thuc).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Payload = { id: string; company: string; tax_code: string; domain: string; max_users: number; modules: string[]; issued_at: string; valid_from: string; valid_until: string; note: string }
type Check = { valid: boolean; reason: string; days_left: number | null; payload: Payload; key_id: string }
type Doc = { code: string; label: string; title: string; signed_at: number; valid: boolean }
type Signing = { key: { fingerprint: string; public_key: string } | null; key_error?: string; installed: Check | null; issued: { id: string; created_at: number; created_by: string; check: Check }[]; documents: Doc[] }
const client = useQueryClient()
const q = useQuery({ queryKey: ["/api/v1/signing"], queryFn: () => api<{ data: Signing }>("/api/v1/signing") })
const d = computed(() => q.data.value?.data)
const refresh = () => client.invalidateQueries({ queryKey: ["/api/v1/signing"] })
const busy = ref(false)
const dmy = (v: string) => (v ? v.split("-").reverse().join("/") : "không thời hạn")

async function makeKey() {
  if (!(await askConfirm({ kind: "key", title: "Tạo khóa ký 3RDVN?", body: "Chỉ tạo một lần. Khóa bí mật nằm trên máy chủ (secrets/3rdvn-sign.key) — hãy chép một bản cất riêng: mất khóa thì không cấp được bản quyền mới cùng chữ ký.", ok: "Tạo khóa" }))) return
  busy.value = true
  try {
    await api("/api/v1/signing/key", { method: "POST" })
    await refresh()
    toast({ tone: "success", title: "Đã tạo khóa ký 3RDVN" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tạo được khóa") })
  } finally {
    busy.value = false
  }
}
const copied = ref(false)
async function copyKey() {
  try {
    await navigator.clipboard.writeText(d.value?.key?.public_key ?? "")
    copied.value = true
    setTimeout(() => (copied.value = false), 1500)
  } catch {
    toast({ tone: "error", title: "Không sao chép được" })
  }
}

// This system's license: check a file, then keep it.
const fileInput = ref<HTMLInputElement | null>(null)
const checked = ref<Check | null>(null)
async function pickLicense(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ""
  if (!file) return
  const body = new FormData()
  body.append("file", file)
  busy.value = true
  try {
    checked.value = (await api<{ data: Check }>("/api/v1/signing/install", { method: "POST", body })).data
    await refresh()
    toast({ tone: checked.value.valid ? "success" : "error", title: checked.value.valid ? "Bản quyền hợp lệ, đã lưu" : checked.value.reason })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đọc được file") })
  } finally {
    busy.value = false
  }
}

// Issue a license to a company.
const issueOpen = ref(false)
const form = reactive({ company: "", tax_code: "", domain: "", max_users: null as number | null, valid_from: "", valid_until: "", note: "" })
async function issue() {
  busy.value = true
  try {
    const res = await api<{ data: { id: string } }>("/api/v1/signing/licenses", { method: "POST", body: { ...form, max_users: form.max_users ?? 0 } })
    issueOpen.value = false
    Object.assign(form, { company: "", tax_code: "", domain: "", max_users: null, valid_from: "", valid_until: "", note: "" })
    await refresh()
    toast({ tone: "success", title: `Đã cấp bản quyền ${res.data.id}` })
    await downloadFile(`/api/v1/signing/licenses/${res.data.id}/file`, `${res.data.id}.3rdlic`)
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không cấp được") })
  } finally {
    busy.value = false
  }
}
const download = (id: string) => downloadFile(`/api/v1/signing/licenses/${id}/file`, `${id}.3rdlic`).catch((err) => toast({ tone: "error", title: errorMessage(err, "Không tải được") }))
const statusText = (c: Check) => (c.valid ? (c.days_left != null ? `Còn ${c.days_left} ngày` : "Không thời hạn") : c.reason)
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Hệ thống" title="Bản quyền & chữ ký số" description="Khóa ký của 3RDVN, bản quyền của hệ thống này, bản quyền cấp cho công ty khác và các chứng từ HUB đã ký." />
    <p v-if="q.isError.value" class="sg-note sg-note--bad">{{ errorMessage(q.error.value, "Không tải được") }}</p>

    <template v-else-if="d">
      <section class="nova-card sg-card">
        <h2><KeyRound :size="18" /> Khóa ký 3RDVN</h2>
        <template v-if="d.key">
          <div class="sg-kv"><span>Dấu vân tay</span><code class="sg-fp">{{ d.key.fingerprint }}</code></div>
          <div class="sg-kv"><span>Khóa công khai</span><code class="sg-pub">{{ d.key.public_key }}</code><button type="button" class="btn" @click="copyKey">{{ copied ? "Đã chép" : "Sao chép" }}</button></div>
          <p class="sg-muted">Khóa bí mật chỉ nằm trên máy chủ: <code>secrets/3rdvn-sign.key</code>. Hãy chép một bản cất nơi an toàn — khóa này không nằm trong bản sao lưu.</p>
        </template>
        <template v-else>
          <p class="sg-muted">{{ d.key_error || "Chưa có khóa. Tạo khóa để cấp bản quyền và ký chứng từ." }}</p>
          <div><Button type="button" :disabled="busy" @click="makeKey"><KeyRound :size="15" /> Tạo khóa ký 3RDVN</Button></div>
        </template>
      </section>

      <section class="nova-card sg-card">
        <h2><BadgeCheck :size="18" /> Bản quyền của hệ thống này</h2>
        <div v-if="d.installed" class="sg-lic" :class="d.installed.valid ? 'is-ok' : 'is-bad'">
          <component :is="d.installed.valid ? ShieldCheck : ShieldAlert" :size="28" />
          <div>
            <b>{{ d.installed.payload.company }}</b>
            <small>{{ d.installed.payload.id }} · hiệu lực {{ dmy(d.installed.payload.valid_from) }} – {{ dmy(d.installed.payload.valid_until) }}{{ d.installed.payload.max_users ? ` · tối đa ${d.installed.payload.max_users} người dùng` : "" }}{{ d.installed.payload.domain ? ` · ${d.installed.payload.domain}` : "" }}</small>
            <strong>{{ statusText(d.installed) }}</strong>
          </div>
        </div>
        <p v-else class="sg-muted">Chưa tải bản quyền lên.</p>
        <div><button type="button" class="btn" :disabled="busy" @click="fileInput?.click()"><Upload :size="15" /> Tải file bản quyền (.3rdlic)</button></div>
        <input ref="fileInput" type="file" accept=".3rdlic,.json,application/json" hidden @change="pickLicense" />
        <p v-if="checked && !checked.valid" class="sg-note sg-note--bad">{{ checked.reason }}</p>
        <p class="sg-muted">Hệ thống này chỉ hiển thị và nhắc khi bản quyền sắp hết hạn, không tự khóa.</p>
      </section>

      <section class="nova-card sg-card">
        <div class="sg-head"><h2><FileSignature :size="18" /> Bản quyền đã cấp</h2><Button type="button" :disabled="!d.key || busy" @click="issueOpen = true">Cấp bản quyền</Button></div>
        <p v-if="!d.key" class="sg-muted">Tạo khóa ký trước.</p>
        <div v-else-if="d.issued.length" class="sg-scroll">
          <table class="sg-table">
            <thead><tr><th>Mã</th><th>Công ty</th><th>Hiệu lực</th><th>Người dùng</th><th>Tình trạng</th><th>Cấp lúc</th><th /></tr></thead>
            <tbody>
              <tr v-for="l in d.issued" :key="l.id">
                <td><code>{{ l.id }}</code></td>
                <td><b>{{ l.check.payload.company }}</b><small>{{ [l.check.payload.tax_code, l.check.payload.domain].filter(Boolean).join(" · ") }}</small></td>
                <td>{{ dmy(l.check.payload.valid_from) }} – {{ dmy(l.check.payload.valid_until) }}</td>
                <td>{{ l.check.payload.max_users || "Không giới hạn" }}</td>
                <td><span :class="l.check.valid ? 'sg-ok' : 'sg-bad'">{{ statusText(l.check) }}</span></td>
                <td>{{ formatStamp(new Date(l.created_at * 1000).toISOString()) }}<small>{{ l.created_by }}</small></td>
                <td><button type="button" class="btn" @click="download(l.id)"><Download :size="14" /> File</button></td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-else class="sg-muted">Chưa cấp bản quyền nào.</p>
      </section>

      <section class="nova-card sg-card">
        <h2><ShieldCheck :size="18" /> Chứng từ đã ký</h2>
        <p class="sg-muted">Hợp đồng HUB tự duyệt và phiếu chi rút tiền được ký bằng khóa 3RDVN. Ai có mã đều kiểm tra được tại trang xác thực (không hiện thông tin cá nhân). Đây là chữ ký điện tử của 3RDVN, không phải chữ ký số do CA (MISA/VNPT…) cấp.</p>
        <div v-if="d.documents.length" class="sg-scroll">
          <table class="sg-table">
            <thead><tr><th>Mã xác thực</th><th>Loại</th><th>Chứng từ</th><th>Ký lúc</th><th /></tr></thead>
            <tbody>
              <tr v-for="x in d.documents" :key="x.code">
                <td><code>{{ x.code }}</code></td><td>{{ x.label }}</td><td>{{ x.title }}</td>
                <td>{{ formatStamp(new Date(x.signed_at * 1000).toISOString()) }}</td>
                <td><NuxtLink :to="`/xac-thuc/${x.code}`" target="_blank">Xem trang xác thực</NuxtLink></td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-else class="sg-muted">Chưa có chứng từ nào được ký{{ d.key ? "" : " (cần tạo khóa trước)" }}.</p>
      </section>
    </template>

    <FormDialog v-model:open="issueOpen" title="Cấp bản quyền" description="File bản quyền được ký bằng khóa 3RDVN; hệ thống của khách kiểm tra chữ ký và ngày hiệu lực." :dirty="Boolean(form.company)">
      <form class="sg-form" @submit.prevent="issue">
        <Field label="Tên công ty *"><Input v-model="form.company" maxlength="300" /></Field>
        <div class="sg-two">
          <Field label="Mã số thuế"><Input v-model="form.tax_code" maxlength="30" /></Field>
          <Field label="Tên miền"><Input v-model="form.domain" placeholder="hub.congty.vn" maxlength="200" /></Field>
        </div>
        <div class="sg-two">
          <Field label="Hiệu lực từ"><Input v-model="form.valid_from" type="date" /></Field>
          <Field label="Hết hạn (trống = không thời hạn)"><Input v-model="form.valid_until" type="date" /></Field>
        </div>
        <Field label="Số người dùng tối đa (trống = không giới hạn)"><Input v-model.number="form.max_users" type="number" min="0" placeholder="Không giới hạn" /></Field>
        <Field label="Ghi chú"><Textarea v-model="form.note" rows="2" maxlength="300" /></Field>
        <div class="sg-foot"><Button type="submit" :disabled="busy || !form.company.trim()">Cấp & tải file</Button></div>
      </form>
    </FormDialog>
  </div>
</template>
<style scoped>
.sg-card { display: grid; gap: 12px; }
.sg-card h2 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 1.02rem; color: var(--hub-text, inherit); }
.sg-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; }
.sg-kv { display: grid; grid-template-columns: 140px minmax(0, 1fr) auto; align-items: center; gap: 12px; }
.sg-kv > span { font-size: .84rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.sg-kv .btn { width: auto !important; }
.sg-fp { justify-self: start; font-size: 1.05rem !important; font-weight: 700; letter-spacing: .06em; }
.sg-pub { overflow-wrap: anywhere; font-size: .8rem !important; }
.sg-muted { margin: 0; font-size: .86rem; line-height: 1.5; color: var(--hub-muted, var(--color-body-subtle)); }
.sg-note { margin: 0; padding: 10px 12px; border-radius: 10px; font-size: .88rem; }
.sg-note--bad { background: rgba(220, 38, 38, .08); color: #b91c1c; }
.sg-lic { display: flex; align-items: center; gap: 14px; padding: 14px 16px; border-radius: 14px; }
.sg-lic > div { display: grid; gap: 2px; }
.sg-lic small { font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.sg-lic.is-ok { background: rgba(5, 150, 105, .08); color: #047857; }
.sg-lic.is-bad { background: rgba(220, 38, 38, .08); color: #b91c1c; }
.sg-lic b { color: var(--hub-text, inherit); }
.sg-card .btn { width: auto !important; display: inline-flex; gap: 6px; align-items: center; }
.sg-scroll { overflow-x: auto; }
.sg-table { width: 100%; border-collapse: collapse; font-size: .87rem; }
.sg-table th, .sg-table td { padding: 8px; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); text-align: left; vertical-align: top; }
.sg-table th { font-size: .74rem; text-transform: uppercase; letter-spacing: .04em; color: var(--hub-muted, var(--color-body-subtle)); }
.sg-table td small { display: block; font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); }
.sg-table a { color: var(--hub-accent, #6d4aff); font-weight: 600; }
.sg-ok { color: #047857; font-weight: 700; }
.sg-bad { color: #b91c1c; font-weight: 700; }
.sg-form { display: grid; gap: 12px; }
.sg-two { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.sg-foot { display: flex; justify-content: flex-end; }
@media (max-width: 700px) { .sg-kv, .sg-two { grid-template-columns: 1fr; } }
</style>
