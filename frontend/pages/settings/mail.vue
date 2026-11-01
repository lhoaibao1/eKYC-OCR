<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { CheckCircle2, CircleAlert, ExternalLink, KeyRound, Mails, Pencil, Plus, Send, Server, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Settings → Gửi mail: every mail sender (the main one and up to five more), what each is for, and which kind of
// mail goes out through which. A sender is either an SMTP account or the Brevo API (API key over HTTPS).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Sender = {
  id: string; name: string; main: boolean; provider: "smtp" | "brevo_api"; has_api_key: boolean; purpose: string
  host: string; port: number; security: string; username: string; has_password: boolean; from_email: string; from_name: string; reply_to: string; ready: boolean
}
type Data = { profiles: Sender[]; routes: Record<string, string>; kinds: { key: string; label: string }[] }

const client = useQueryClient()
const session = useSessionStore()
const key = ["/api/v1/tenant/smtp-profiles"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Data }>("/api/v1/tenant/smtp-profiles") })
const data = computed(() => query.data.value?.data)
const extras = computed(() => (data.value?.profiles ?? []).filter((p) => !p.main))

const securities = [
  { value: "starttls", label: "STARTTLS (cổng 587)" },
  { value: "tls", label: "SSL/TLS (cổng 465)" },
  { value: "none", label: "Không mã hóa (chỉ máy chủ nội bộ)" },
]
const blank = () => ({
  id: "", name: "", main: false, provider: "smtp" as Sender["provider"], purpose: "", api_key: "", has_api_key: false,
  host: "", port: 587, security: "starttls", username: "", password: "", has_password: false, from_email: "", from_name: "", reply_to: "",
})
const form = reactive(blank())
const open = ref(false)
const busy = ref(false)
function edit(p?: Sender) {
  Object.assign(form, blank(), p ? { ...p, password: "", api_key: "" } : {})
  open.value = true
}
type Preset = "brevo_api" | "brevo_smtp" | "resend" | "gmail"
function preset(p: Preset) {
  if (p === "brevo_api") Object.assign(form, { provider: "brevo_api" })
  if (p === "brevo_smtp") Object.assign(form, { provider: "smtp", host: "smtp-relay.brevo.com", port: 587, security: "starttls", username: form.username === "resend" ? "" : form.username })
  if (p === "resend") Object.assign(form, { provider: "smtp", host: "smtp.resend.com", port: 465, security: "tls", username: "resend" })
  if (p === "gmail") Object.assign(form, { provider: "smtp", host: "smtp.gmail.com", port: 587, security: "starttls", username: form.username === "resend" ? "" : form.username })
}
watch(() => form.security, (s) => {
  if (s === "tls" && Number(form.port) === 587) form.port = 465
  if (s === "starttls" && Number(form.port) === 465) form.port = 587
})
async function save() {
  busy.value = true
  try {
    const body = {
      name: form.name, provider: form.provider, purpose: form.purpose, host: form.host, port: Number(form.port) || 0, security: form.security,
      username: form.username, from_email: form.from_email, from_name: form.from_name, reply_to: form.reply_to,
      ...(form.password ? { password: form.password } : {}), ...(form.api_key ? { api_key: form.api_key } : {}),
    }
    const res = await api<{ data: Data }>(form.id ? `/api/v1/tenant/smtp-profiles/${form.id}` : "/api/v1/tenant/smtp-profiles", { method: form.id ? "PUT" : "POST", body })
    client.setQueryData(key, res)
    client.invalidateQueries({ queryKey: ["/api/v1/auth/signup"] })
    client.invalidateQueries({ queryKey: ["/api/v1/tenant/signup-settings"] })
    open.value = false
    toast({ tone: "success", title: "Đã lưu kênh gửi mail" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
async function remove(p: Sender) {
  if (!(await askConfirm({ kind: "delete", title: `Xóa “${p.name}”? Các loại thư đang dùng nó sẽ quay về kênh Chính.` }))) return
  try {
    client.setQueryData(key, await api<{ data: Data }>(`/api/v1/tenant/smtp-profiles/${p.id}`, { method: "DELETE" }))
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  }
}
const testTo = ref("")
watchEffect(() => { if (!testTo.value && session.user?.email) testTo.value = session.user.email })
const testing = ref("")
async function test(p: Sender) {
  if (!testTo.value) return toast({ tone: "error", title: "Nhập email nhận thư thử ở trên" })
  testing.value = p.id
  try {
    await api(`/api/v1/tenant/smtp-profiles/${p.id}/test`, { method: "POST", body: { to: testTo.value } })
    toast({ tone: "success", title: `Đã gửi thư thử qua “${p.name}”`, description: `Kiểm tra hộp thư ${testTo.value} (cả mục Spam).` })
  } catch (err) {
    toast({ tone: "error", title: `“${p.name}” gửi thử thất bại`, description: errorMessage(err, "") })
  } finally {
    testing.value = ""
  }
}
async function route(kind: string, id: string) {
  try {
    client.setQueryData(key, await api<{ data: Data }>("/api/v1/tenant/smtp-routes", { method: "PUT", body: { ...(data.value?.routes ?? {}), [kind]: id } }))
    toast({ tone: "success", title: "Đã đổi kênh gửi" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  }
}
const senderOptions = computed(() => (data.value?.profiles ?? []).map((p) => ({
  value: p.main ? "" : p.id,
  label: `${p.name}${p.from_email ? ` · ${p.from_email}` : ""}${p.ready ? "" : " (chưa đủ cấu hình)"}`,
})))
const usedBy = (p: Sender) => (data.value?.kinds ?? []).filter((k) => (data.value?.routes[k.key] ?? "") === (p.main ? "" : p.id)).map((k) => k.label)
const kindLabel = (p: Sender) => (p.provider === "brevo_api" ? "Brevo API" : "SMTP")
const where = (p: Sender) => (p.provider === "brevo_api" ? "api.brevo.com (HTTPS)" : p.host ? `${p.host}:${p.port}` : "chưa có máy chủ")
const guide = ref<"brevo" | "resend" | "gmail">("brevo")
</script>
<template>
  <div class="ml-page">
    <PhoneHead title="Gửi mail" />
    <div class="ml-top">
      <div>
        <NuxtLink to="/setting" class="ml-back">← Cài đặt</NuxtLink>
        <h1>Gửi mail</h1>
        <p>Các kênh gửi thư của hệ thống, công dụng của từng kênh, và loại thư nào đi qua kênh nào.</p>
      </div>
      <Button type="button" :disabled="extras.length >= 5" @click="edit()"><Plus :size="15" /> Thêm kênh gửi</Button>
    </div>

    <LoadingState v-if="query.isPending.value" />
    <div v-else class="ml-layout">
      <div class="ml-main">
        <section class="nova-card ml-card">
          <header class="ml-head"><span class="ml-icon"><Mails :size="20" /></span><div><h2>Kênh gửi</h2><p>Kênh <b>Chính</b> là mặc định cho mọi thư. Thêm kênh khác để tách thư theo công dụng (tài khoản, nhân sự, thông báo…).</p></div></header>
          <div class="ml-testto">
            <Input v-model="testTo" placeholder="Email nhận thư thử" spellcheck="false" aria-label="Email nhận thư thử" />
            <span>Bấm <Send :size="13" /> ở từng kênh để gửi thư thử tới địa chỉ này.</span>
          </div>
          <ul class="ml-list">
            <li v-for="p in data?.profiles ?? []" :key="p.id" :class="{ 'is-main': p.main }">
              <div class="ml-info">
                <div class="ml-name">
                  <b>{{ p.name }}</b>
                  <span class="ml-chip">{{ kindLabel(p) }}</span>
                  <span v-if="p.ready" class="ml-ok"><CheckCircle2 :size="14" /> Sẵn sàng</span>
                  <span v-else class="ml-warn"><CircleAlert :size="14" /> Chưa đủ cấu hình</span>
                </div>
                <span class="ml-sub">{{ p.from_name || "—" }} &lt;{{ p.from_email || "chưa có email gửi" }}&gt; · {{ where(p) }}</span>
                <span class="ml-purpose">{{ p.purpose || (p.main ? "Kênh mặc định cho mọi thư chưa gán kênh riêng." : "Chưa ghi công dụng.") }}</span>
                <span v-if="usedBy(p).length" class="ml-used">Đang gửi: {{ usedBy(p).join(", ") }}</span>
              </div>
              <div class="ml-acts">
                <button type="button" title="Gửi thử" :disabled="!p.ready || testing === p.id" @click="test(p)"><Send :size="15" /></button>
                <button type="button" title="Sửa" @click="edit(p)"><Pencil :size="15" /></button>
                <button v-if="!p.main" type="button" title="Xóa" class="ml-del" @click="remove(p)"><Trash2 :size="15" /></button>
              </div>
            </li>
          </ul>
        </section>

        <section class="nova-card ml-card">
          <header class="ml-head"><span class="ml-icon"><Server :size="20" /></span><div><h2>Loại thư → kênh gửi</h2><p>Mỗi loại thư chọn một kênh. Kênh bị xóa hoặc chưa đủ cấu hình thì thư tự đi qua kênh Chính.</p></div></header>
          <div v-for="k in data?.kinds ?? []" :key="k.key" class="ml-route">
            <span>{{ k.label }}</span>
            <Select :model-value="data?.routes[k.key] ?? ''" :options="senderOptions" placeholder="" @update:model-value="route(k.key, String($event ?? ''))" />
          </div>
          <p class="ml-note">Nội dung từng loại thư sửa ở <NuxtLink to="/setting/mail-templates">Mẫu email</NuxtLink>.</p>
        </section>
      </div>

      <aside class="nova-card ml-guide">
        <h2><KeyRound :size="18" /> Brevo: khóa nào dùng vào đâu?</h2>
        <dl class="ml-keys">
          <dt>API key <code>xkeysib-…</code></dt>
          <dd><b>Nên dùng.</b> Chọn kiểu <b>Brevo API</b>, dán vào ô API key. Thư gửi qua HTTPS nên không lo máy chủ chặn cổng SMTP, báo lỗi rõ ràng. Lấy ở Brevo → <b>SMTP &amp; API → API Keys</b>.</dd>
          <dt>SMTP key <code>xsmtpsib-…</code></dt>
          <dd>Chọn kiểu <b>SMTP</b>, máy chủ <code>smtp-relay.brevo.com</code> cổng 587 STARTTLS. <b>Tài khoản</b> là mục <i>Login</i> (dạng <code>…@smtp-brevo.com</code>), <b>Mật khẩu</b> là SMTP key. Lấy ở <b>SMTP &amp; API → SMTP</b>.</dd>
          <dt>MCP</dt>
          <dd>Dùng để nối trợ lý AI (Claude, Cursor…) với tài khoản Brevo để đọc và soạn chiến dịch. <b>Web này không dùng tới</b>, không cần dán vào đây.</dd>
        </dl>
        <p class="ml-note">Dù dùng khóa nào, <b>Email người gửi</b> phải là người gửi đã xác thực trong Brevo (<b>Senders, Domains &amp; Dedicated IPs</b>), ví dụ <code>no-reply@3rdvn.io.vn</code>.</p>
        <div class="ml-tabs" role="tablist">
          <button type="button" role="tab" :aria-selected="guide === 'brevo'" @click="guide = 'brevo'">Brevo</button>
          <button type="button" role="tab" :aria-selected="guide === 'resend'" @click="guide = 'resend'">Resend</button>
          <button type="button" role="tab" :aria-selected="guide === 'gmail'" @click="guide = 'gmail'">Gmail</button>
        </div>
        <ol v-if="guide === 'brevo'" class="ml-steps">
          <li>Brevo → <b>Senders, Domains</b>: thêm và xác thực tên miền (DKIM, DMARC). <a href="https://app.brevo.com/senders/list" target="_blank" rel="noopener">Mở <ExternalLink :size="12" /></a></li>
          <li><b>SMTP &amp; API → API Keys → Generate</b>, chép khóa <code>xkeysib-…</code>.</li>
          <li>Ở đây bấm <b>Sửa</b> kênh Chính (hoặc <b>Thêm kênh gửi</b>) → nút <b>Brevo API</b> → dán API key, điền email và tên người gửi → Lưu.</li>
          <li>Bấm <Send :size="12" /> để gửi thử. Gói Free: 300 thư/ngày.</li>
        </ol>
        <ol v-else-if="guide === 'resend'" class="ml-steps">
          <li><a href="https://resend.com/domains" target="_blank" rel="noopener">resend.com/domains <ExternalLink :size="12" /></a>: thêm tên miền, thêm bản ghi DNS tới khi <b>Verified</b>.</li>
          <li><b>API Keys → Create</b> (Sending access), chép <code>re_…</code>.</li>
          <li>Nút <b>Resend</b> trong hộp sửa điền sẵn máy chủ; dán key vào <b>Mật khẩu SMTP</b>.</li>
        </ol>
        <ol v-else class="ml-steps">
          <li>Bật xác minh 2 bước cho Google, tạo <a href="https://myaccount.google.com/apppasswords" target="_blank" rel="noopener">Mật khẩu ứng dụng <ExternalLink :size="12" /></a>.</li>
          <li>Nút <b>Gmail</b> trong hộp sửa; tài khoản và email gửi là địa chỉ Gmail, mật khẩu là chuỗi 16 ký tự.</li>
          <li>Khoảng 500 thư/ngày.</li>
        </ol>
      </aside>
    </div>

    <FormDialog v-model:open="open" :title="form.main ? 'Sửa kênh Chính' : form.id ? `Sửa “${form.name}”` : 'Thêm kênh gửi'" description="Khóa và mật khẩu không hiện lại sau khi lưu; để trống là giữ nguyên." size="lg">
      <form class="ml-form" @submit.prevent="save">
        <div class="ml-presets" role="group" aria-label="Chọn nhanh">
          <button type="button" :aria-pressed="form.provider === 'brevo_api'" @click="preset('brevo_api')">Brevo API</button>
          <button type="button" :aria-pressed="form.provider === 'smtp' && form.host === 'smtp-relay.brevo.com'" @click="preset('brevo_smtp')">Brevo SMTP</button>
          <button type="button" :aria-pressed="form.provider === 'smtp' && form.host === 'smtp.resend.com'" @click="preset('resend')">Resend</button>
          <button type="button" :aria-pressed="form.provider === 'smtp' && form.host === 'smtp.gmail.com'" @click="preset('gmail')">Gmail</button>
          <button type="button" :aria-pressed="form.provider === 'smtp' && !['smtp-relay.brevo.com', 'smtp.resend.com', 'smtp.gmail.com'].includes(form.host)" @click="form.provider = 'smtp'">SMTP khác</button>
        </div>
        <div class="ml-grid">
          <Field v-if="!form.main" label="Tên kênh"><Input v-model="form.name" placeholder="Ví dụ: Nhân sự" maxlength="60" /></Field>
          <Field label="Công dụng" :class="{ 'ml-span': form.main }"><Input v-model="form.purpose" maxlength="300" placeholder="Ví dụ: Thư mời thành viên, gửi từ phòng nhân sự" /></Field>
        </div>
        <template v-if="form.provider === 'brevo_api'">
          <Field label="Brevo API key"><Input v-model="form.api_key" type="password" autocomplete="new-password" :placeholder="form.has_api_key ? 'Đã lưu. Để trống nếu giữ nguyên' : 'xkeysib-…'" /></Field>
        </template>
        <template v-else>
          <div class="ml-grid">
            <Field label="Máy chủ SMTP"><Input v-model="form.host" placeholder="smtp-relay.brevo.com" spellcheck="false" /></Field>
            <div class="ml-grid">
              <Field label="Cổng"><Input v-model.number="form.port" type="number" min="1" max="65535" /></Field>
              <Field label="Bảo mật"><Select v-model="form.security" :options="securities" placeholder="" /></Field>
            </div>
            <Field label="Tài khoản SMTP"><Input v-model="form.username" autocomplete="off" spellcheck="false" :placeholder="form.host === 'smtp-relay.brevo.com' ? 'Login của Brevo, dạng …@smtp-brevo.com' : form.host === 'smtp.resend.com' ? 'resend' : 'ban@gmail.com'" /></Field>
            <Field label="Mật khẩu / SMTP key"><Input v-model="form.password" type="password" autocomplete="new-password" :placeholder="form.has_password ? 'Đã lưu. Để trống nếu giữ nguyên' : 'Mật khẩu hoặc SMTP key'" /></Field>
          </div>
        </template>
        <div class="ml-grid">
          <Field label="Email người gửi"><Input v-model="form.from_email" placeholder="no-reply@3rdvn.io.vn" spellcheck="false" /></Field>
          <Field label="Tên người gửi"><Input v-model="form.from_name" maxlength="80" placeholder="3RDHub Vietnam" /></Field>
        </div>
        <Field label="Email nhận trả lời (không bắt buộc)"><Input v-model="form.reply_to" spellcheck="false" /></Field>
        <Button type="submit" :disabled="busy">{{ "Lưu" }}</Button>
      </form>
    </FormDialog>
  </div>
</template>
<style scoped>
.ml-page { display: grid; gap: 16px; }
.ml-top { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.ml-top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.ml-top p { margin: 6px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.ml-back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.ml-layout { display: grid; grid-template-columns: minmax(0, 1fr) minmax(300px, 400px); gap: 16px; align-items: start; }
.ml-main { display: grid; gap: 16px; min-width: 0; }
.ml-card { display: grid; gap: 14px; }
.ml-head { display: flex; gap: 14px; align-items: flex-start; }
.ml-head h2 { margin: 0; font-size: 1.1rem; font-weight: 600; }
.ml-head p { margin: 4px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .86rem; line-height: 1.5; }
.ml-icon { display: grid; place-items: center; flex: none; width: 44px; height: 44px; border-radius: 12px; color: var(--hub-accent, var(--color-brand)); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); }
.ml-testto { display: grid; grid-template-columns: minmax(0, 320px) minmax(0, 1fr); gap: 10px; align-items: center; font-size: .84rem; color: var(--hub-muted, var(--color-body-subtle)); }
.ml-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 10px; }
.ml-list li { display: flex; gap: 12px; align-items: flex-start; padding: 12px 14px; border: 1px solid var(--color-border-default); border-radius: 14px; }
.ml-list li.is-main { border-color: color-mix(in srgb, var(--hub-accent, #6d4aff) 45%, transparent); }
.ml-info { flex: 1; min-width: 0; display: grid; gap: 3px; }
.ml-name { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.ml-chip { padding: 1px 8px; border-radius: 999px; font-size: .72rem; font-weight: 600; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); }
.ml-ok, .ml-warn { display: inline-flex; align-items: center; gap: 4px; font-size: .76rem; }
.ml-ok { color: #16a34a; }
.ml-warn { color: #d97706; }
.ml-sub { color: var(--hub-muted, var(--color-body-subtle)); font-size: .84rem; overflow-wrap: anywhere; }
.ml-purpose { font-size: .88rem; }
.ml-used { font-size: .8rem; color: var(--hub-accent, #6d4aff); }
.ml-acts { display: flex; gap: 4px; }
.ml-acts button { display: grid; place-items: center; width: 32px; height: 32px; border: 1px solid var(--color-border-default); border-radius: 8px; background: transparent; color: inherit; cursor: pointer; }
.ml-acts button:disabled { opacity: .4; cursor: default; }
.ml-del { color: #dc2626 !important; }
.ml-route { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr); align-items: center; gap: 12px; font-size: .9rem; }
.ml-note { margin: 0; font-size: .84rem; color: var(--hub-muted, var(--color-body-subtle)); line-height: 1.5; }
.ml-guide { display: grid; gap: 12px; }
.ml-guide h2 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 1.05rem; font-weight: 600; color: inherit; }
.ml-keys { margin: 0; display: grid; gap: 4px; font-size: .86rem; line-height: 1.5; }
.ml-keys dt { font-weight: 700; margin-top: 8px; }
.ml-keys dd { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); }
.ml-keys code, .ml-note code, .ml-steps code { font-size: .8rem; padding: 1px 5px; border-radius: 5px; background: color-mix(in srgb, currentColor 8%, transparent); }
.ml-tabs, .ml-presets { display: flex; flex-wrap: wrap; gap: 6px; }
.ml-tabs button, .ml-presets button { padding: 5px 12px; border-radius: 999px; border: 1px solid var(--color-border-default); background: transparent; color: inherit; font: inherit; font-size: .84rem; cursor: pointer; }
.ml-tabs button[aria-selected="true"], .ml-presets button[aria-pressed="true"] { background: var(--hub-accent, #6d4aff) !important; border-color: transparent; color: #fff !important; }
/* Small icons inside sentences stay on the line. */
.ml-testto span :deep(svg), .ml-steps :deep(svg), .ml-note :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.ml-steps a { white-space: nowrap; }
.ml-steps { margin: 0; padding-left: 20px; display: grid; gap: 6px; font-size: .86rem; line-height: 1.5; }
.ml-form { display: grid; gap: 12px; }
.ml-grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 12px; }
.ml-span { grid-column: 1 / -1; }
@media (max-width: 1100px) { .ml-layout { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 640px) { .ml-grid, .ml-route, .ml-testto { grid-template-columns: minmax(0, 1fr); } }
</style>
