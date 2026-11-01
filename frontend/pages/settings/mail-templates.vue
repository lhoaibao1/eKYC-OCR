<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { normalizeImage } from "~/lib/image/normalize"
import { AlignCenter, AlignLeft, ImageUp, KeyRound, MailCheck, Palette, PenLine, RotateCcw, Save, Send, UserCheck, UserPlus, AtSign } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Tpl = { subject: string; heading: string; body: string; button: string; footer: string }
type Kind = "verify" | "reset" | "exists" | "invite" | "email_change" | "welcome" | "contract_otp" | "contract_request"
type Design = {
  logo_mode: "brand" | "custom" | "none"
  logo_url: string
  logo_width: number
  align: "left" | "center"
  show_brand: boolean
  accent: string
  heading_color: string
  text_color: string
  background: string
  card: string
  button_color: string
  button_text_color: string
  button_radius: number
  signature: string
  footer_note: string
  show_fallback: boolean
  fallback_text: string
}
type TemplatesPayload = { templates: Record<Kind, Tpl>; defaults: Record<Kind, Tpl> }
type DesignPayload = { design: Design; defaults: Design; from_name: string; from_email: string; reply_to: string; brand_logo: string; public_url: string }

const { can } = useAccess()
const manage = computed(() => can("settings.manage"))
const session = useSessionStore()
const client = useQueryClient()
const tplKey = ["/api/v1/tenant/mail-templates"]
const designKey = ["/api/v1/tenant/mail-design"]
const tplQuery = useQuery({ queryKey: tplKey, queryFn: () => api<{ data: TemplatesPayload }>("/api/v1/tenant/mail-templates") })
const designQuery = useQuery({ queryKey: designKey, queryFn: () => api<{ data: DesignPayload }>("/api/v1/tenant/mail-design") })

const section = ref<"content" | "design">("content")
const kinds: { key: Kind; label: string; hint: string; icon: typeof MailCheck }[] = [
  { key: "verify", label: "Xác nhận đăng ký", hint: "Khi có người tạo tài khoản", icon: MailCheck },
  { key: "reset", label: "Đặt lại mật khẩu", hint: "Khi bấm Quên mật khẩu", icon: KeyRound },
  { key: "exists", label: "Đã có tài khoản", hint: "Khi đăng ký bằng email đã có", icon: UserCheck },
  { key: "invite", label: "Thư mời thành viên", hint: "Khi thêm thành viên không đặt mật khẩu", icon: UserPlus },
  { key: "email_change", label: "Đổi email", hint: "Khi ai đó đổi email đăng nhập", icon: AtSign },
  { key: "welcome", label: "Tài khoản đã khởi tạo", hint: "Thành viên chuyển từ hệ thống cũ (giữ mã NV): tên đăng nhập + mật khẩu", icon: UserPlus },
  { key: "contract_request", label: "Yêu cầu ký hợp đồng", hint: "Khi admin bấm Yêu cầu ký / Nhắc lại / Tạo lại HĐ", icon: PenLine },
  { key: "contract_otp", label: "Mã ký hợp đồng", hint: "Khi thành viên bấm Ký hợp đồng: mã OTP 6 số", icon: PenLine },
]
const vars = [
  { key: "ten", label: "Họ tên" },
  { key: "email", label: "Email" },
  { key: "thuong_hieu", label: "Tên thương hiệu" },
  { key: "thoi_han", label: "Thời hạn link" },
  { key: "email_cu", label: "Email cũ (thư đổi email)" },
  { key: "ma_nv", label: "Mã NV (thư khởi tạo)" },
  { key: "mat_khau", label: "Mật khẩu ban đầu (thư khởi tạo)" },
  { key: "ma", label: "Mã OTP (thư ký hợp đồng)" },
  { key: "so_hop_dong", label: "Số hợp đồng (thư ký hợp đồng)" },
]
const active = ref<Kind>("verify")
const blankTpl = (): Tpl => ({ subject: "", heading: "", body: "", button: "", footer: "" })
const drafts = reactive<Record<Kind, Tpl>>({ verify: blankTpl(), reset: blankTpl(), exists: blankTpl(), invite: blankTpl(), email_change: blankTpl(), welcome: blankTpl(), contract_otp: blankTpl(), contract_request: blankTpl() })
const tplPristine = ref("")
watch(() => tplQuery.data.value?.data, (d) => {
  if (!d) return
  for (const k of ["verify", "reset", "exists", "invite", "email_change", "welcome", "contract_otp", "contract_request"] as const) if (d.templates[k]) Object.assign(drafts[k], d.templates[k])
  tplPristine.value = JSON.stringify(drafts)
}, { immediate: true })
const draft = computed(() => drafts[active.value])

const design = reactive<Design>({} as Design)
const sender = reactive({ from_name: "", from_email: "", reply_to: "" })
const designPristine = ref("")
watch(() => designQuery.data.value?.data, (d) => {
  if (!d) return
  Object.assign(design, d.design)
  Object.assign(sender, { from_name: d.from_name, from_email: d.from_email, reply_to: d.reply_to })
  designPristine.value = JSON.stringify({ design, sender })
}, { immediate: true })

const dirty = computed(() =>
  (tplPristine.value !== "" && JSON.stringify(drafts) !== tplPristine.value) ||
  (designPristine.value !== "" && JSON.stringify({ design, sender }) !== designPristine.value))

// Insert a {{variable}} where the cursor was in the last focused field.
type Target = { obj: Record<string, unknown>; field: string; el: HTMLInputElement | HTMLTextAreaElement }
const last = ref<Target | null>(null)
function remember(obj: Record<string, unknown>, field: string, e: FocusEvent) {
  last.value = { obj, field, el: e.target as HTMLInputElement }
}
function insertVar(name: string) {
  const token = `{{${name}}}`
  const t = last.value ?? { obj: draft.value as unknown as Record<string, unknown>, field: "body", el: null as unknown as HTMLInputElement }
  const text = String(t.obj[t.field] ?? "")
  const start = t.el?.selectionStart ?? text.length
  const end = t.el?.selectionEnd ?? text.length
  t.obj[t.field] = text.slice(0, start) + token + text.slice(end)
  nextTick(() => {
    if (!t.el) return
    t.el.focus()
    t.el.setSelectionRange(start + token.length, start + token.length)
  })
}

// Live preview rendered by the server with the unsaved words and design.
const preview = ref({ subject: "", html: "" })
let timer: ReturnType<typeof setTimeout> | undefined
async function refresh() {
  if (!design.accent) return
  try {
    const res = await api<{ data: { subject: string; html: string } }>("/api/v1/tenant/mail-templates/preview", {
      method: "POST",
      body: { kind: active.value, template: draft.value, design },
    })
    preview.value = res.data
  } catch {
    // keep the last good preview while a value is invalid
  }
}
watch([active, () => JSON.stringify(draft.value), () => JSON.stringify(design)], () => {
  clearTimeout(timer)
  timer = setTimeout(refresh, 300)
}, { immediate: true })
onBeforeUnmount(() => clearTimeout(timer))

const saving = ref(false)
async function save() {
  saving.value = true
  try {
    const [t, d] = await Promise.all([
      api<{ data: TemplatesPayload }>("/api/v1/tenant/mail-templates", { method: "PUT", body: { templates: drafts } }),
      api<{ data: DesignPayload }>("/api/v1/tenant/mail-design", { method: "PUT", body: { design, ...sender } }),
    ])
    client.setQueryData(tplKey, t)
    client.setQueryData(designKey, d)
    toast({ tone: "success", title: "Đã lưu email" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
function resetTemplate() {
  const def = tplQuery.data.value?.data.defaults[active.value]
  if (def) Object.assign(drafts[active.value], def)
}
function resetDesign() {
  const def = designQuery.data.value?.data.defaults
  if (def) Object.assign(design, def)
}

const uploading = ref(false)
async function uploadLogo(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  uploading.value = true
  try {
    const body = new FormData()
    body.set("file", await normalizeImage(file))
    const res = await fetch("/api/v1/tenant/mail-design/logo", { method: "POST", credentials: "include", body })
    const payload = await res.json()
    if (!res.ok) throw new Error(payload?.error?.message || "Không tải được ảnh")
    design.logo_url = payload.data.url
    design.logo_mode = "custom"
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tải được ảnh") })
  } finally {
    uploading.value = false
    input.value = ""
  }
}

const testTo = ref("")
watchEffect(() => {
  if (!testTo.value && session.user?.email) testTo.value = session.user.email
})
const testing = ref(false)
async function sendTest() {
  testing.value = true
  try {
    if (JSON.stringify({ design, sender }) !== designPristine.value) await save()
    await api("/api/v1/tenant/mail-templates/preview", { method: "POST", body: { kind: active.value, template: draft.value, design, to: testTo.value } })
    toast({ tone: "success", title: `Đã gửi thư thử tới ${testTo.value}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gửi được") })
  } finally {
    testing.value = false
  }
}

const colors: { key: keyof Design; label: string }[] = [
  { key: "button_color", label: "Nút" },
  { key: "button_text_color", label: "Chữ trên nút" },
  { key: "heading_color", label: "Dòng lớn" },
  { key: "text_color", label: "Chữ nội dung" },
  { key: "accent", label: "Tên thương hiệu" },
  { key: "background", label: "Nền ngoài" },
  { key: "card", label: "Nền thư" },
]
const logoPreview = computed(() => (design.logo_mode === "custom" ? design.logo_url : design.logo_mode === "brand" ? designQuery.data.value?.data.brand_logo : ""))
</script>
<template>
  <div class="mt-page">
    <PhoneHead title="Email" />
    <div class="mt-top">
      <div>
        <NuxtLink to="/setting" class="mt-back">← Cài đặt</NuxtLink>
        <h1>Email</h1>
        <p>Nội dung từng thư, người gửi, logo, màu sắc và chữ ký. Mọi thay đổi hiện ngay ở bản xem trước.</p>
      </div>
      <Button type="button" :disabled="!manage || saving || !dirty" @click="save"><Save :size="15" /> {{ "Lưu" }}</Button>
    </div>

    <LoadingState v-if="tplQuery.isPending.value || designQuery.isPending.value" />
    <div v-else class="mt-layout">
      <div class="mt-left">
        <div class="mt-sections" role="tablist">
          <button type="button" role="tab" :aria-selected="section === 'content'" @click="section = 'content'"><PenLine :size="16" /> Nội dung thư</button>
          <button type="button" role="tab" :aria-selected="section === 'design'" @click="section = 'design'"><Palette :size="16" /> Giao diện &amp; người gửi</button>
        </div>

        <div class="mt-kinds">
          <button v-for="k in kinds" :key="k.key" type="button" :aria-pressed="active === k.key" @click="active = k.key">
            <component :is="k.icon" :size="17" />
            <span><strong>{{ k.label }}</strong><small>{{ k.hint }}</small></span>
          </button>
        </div>

        <!-- Words of the selected email -->
        <section v-if="section === 'content'" class="nova-card mt-card">
          <div class="mt-vars">
            <span>Chèn biến:</span>
            <button v-for="v in vars" :key="v.key" type="button" :title="v.label" :disabled="!manage" @mousedown.prevent @click="insertVar(v.key)" v-text="'{' + '{' + v.key + '}' + '}'" />
          </div>
          <Field label="Tiêu đề thư"><Input v-model="draft.subject" maxlength="150" :disabled="!manage" @focus="remember(draft, 'subject', $event)" /></Field>
          <Field label="Dòng lớn trong thư"><Input v-model="draft.heading" maxlength="150" :disabled="!manage" @focus="remember(draft, 'heading', $event)" /></Field>
          <Field label="Nội dung">
            <textarea v-model="draft.body" class="mt-area" rows="7" maxlength="3000" :disabled="!manage" @focus="remember(draft, 'body', $event)" />
          </Field>
          <p class="mt-hint">Để một dòng trống giữa hai đoạn. Nút bấm tự gắn đường dẫn, không cần dán.</p>
          <div class="mt-pair">
            <Field label="Chữ trên nút"><Input v-model="draft.button" maxlength="40" :disabled="!manage" @focus="remember(draft, 'button', $event)" /></Field>
            <Field label="Ghi chú riêng thư này"><Input v-model="draft.footer" maxlength="400" :disabled="!manage" @focus="remember(draft, 'footer', $event)" /></Field>
          </div>
          <div class="mt-foot">
            <Button type="button" variant="ghost" :disabled="!manage" @click="resetTemplate"><RotateCcw :size="15" /> Nội dung mặc định</Button>
          </div>
        </section>

        <!-- The frame shared by every email -->
        <template v-else>
          <section class="nova-card mt-card">
            <h2 class="mt-h2">Người gửi</h2>
            <div class="mt-pair mt-pair--even">
              <Field label="Tên người gửi"><Input v-model="sender.from_name" maxlength="80" placeholder="3RDHub Vietnam" :disabled="!manage" /></Field>
              <Field label="Email gửi"><Input v-model="sender.from_email" spellcheck="false" placeholder="no-reply@3rdvn.io.vn" :disabled="!manage" /></Field>
            </div>
            <Field label="Trả lời về (Reply-To)"><Input v-model="sender.reply_to" spellcheck="false" placeholder="Để trống nếu không cần, ví dụ hotro@3rdvn.io.vn" :disabled="!manage" /></Field>
            <p class="mt-hint">Email gửi phải thuộc tên miền đã xác thực trên Resend (3rdvn.io.vn).</p>
          </section>

          <section class="nova-card mt-card">
            <h2 class="mt-h2">Logo</h2>
            <div class="mt-logo">
              <div class="mt-logo__preview" :style="{ background: design.card }">
                <img v-if="logoPreview" :src="logoPreview" alt="" :style="{ width: `${Math.min(design.logo_width, 220)}px` }" />
                <span v-else>Không có logo</span>
              </div>
              <div class="mt-logo__opts">
                <div class="mt-seg" role="group" aria-label="Logo">
                  <button type="button" :aria-pressed="design.logo_mode === 'brand'" :disabled="!manage" @click="design.logo_mode = 'brand'">Logo thương hiệu</button>
                  <button type="button" :aria-pressed="design.logo_mode === 'custom'" :disabled="!manage || !design.logo_url" @click="design.logo_mode = 'custom'">Logo riêng</button>
                  <button type="button" :aria-pressed="design.logo_mode === 'none'" :disabled="!manage" @click="design.logo_mode = 'none'">Không</button>
                </div>
                <label class="mt-upload">
                  <ImageUp :size="15" /> {{ "Tải logo riêng cho email" }}
                  <input type="file" accept="image/*,.heic,.heif" :disabled="!manage || uploading" @change="uploadLogo" />
                </label>
                <label class="mt-range">
                  <span>Độ rộng <b>{{ design.logo_width }}px</b></span>
                  <input v-model.number="design.logo_width" type="range" min="40" max="360" step="4" :disabled="!manage || design.logo_mode === 'none'" />
                </label>
              </div>
            </div>
            <div class="mt-inline">
              <span>Căn lề</span>
              <div class="mt-seg" role="group" aria-label="Căn lề">
                <button type="button" :aria-pressed="design.align === 'left'" :disabled="!manage" @click="design.align = 'left'"><AlignLeft :size="15" /> Trái</button>
                <button type="button" :aria-pressed="design.align === 'center'" :disabled="!manage" @click="design.align = 'center'"><AlignCenter :size="15" /> Giữa</button>
              </div>
              <label class="mt-check"><input v-model="design.show_brand" type="checkbox" :disabled="!manage" /> Hiện tên thương hiệu trên dòng lớn</label>
            </div>
          </section>

          <section class="nova-card mt-card">
            <h2 class="mt-h2">Màu sắc</h2>
            <div class="mt-colors">
              <label v-for="c in colors" :key="c.key" class="mt-color">
                <input v-model="(design as any)[c.key]" type="color" :disabled="!manage" />
                <span><strong>{{ c.label }}</strong><small>{{ (design as any)[c.key] }}</small></span>
              </label>
            </div>
            <label class="mt-range">
              <span>Bo góc nút <b>{{ design.button_radius }}px</b></span>
              <input v-model.number="design.button_radius" type="range" min="0" max="30" :disabled="!manage" />
            </label>
          </section>

          <section class="nova-card mt-card">
            <h2 class="mt-h2">Chữ ký và chân thư</h2>
            <Field label="Chữ ký (cuối mọi thư)">
              <textarea v-model="design.signature" class="mt-area" rows="3" maxlength="600" :disabled="!manage" @focus="remember(design as any, 'signature', $event)" />
            </Field>
            <Field label="Chân thư chung (địa chỉ, hotline, website…)">
              <textarea v-model="design.footer_note" class="mt-area" rows="3" maxlength="800" placeholder="Công ty … · Hotline … · 3rdvn.io.vn" :disabled="!manage" @focus="remember(design as any, 'footer_note', $event)" />
            </Field>
            <label class="mt-check"><input v-model="design.show_fallback" type="checkbox" :disabled="!manage" /> Hiện đường dẫn dự phòng dưới nút (cho ai không bấm được nút)</label>
            <Field v-if="design.show_fallback" label="Câu trước đường dẫn dự phòng">
              <Input v-model="design.fallback_text" maxlength="200" :disabled="!manage" />
            </Field>
            <div class="mt-foot">
              <Button type="button" variant="ghost" :disabled="!manage" @click="resetDesign"><RotateCcw :size="15" /> Giao diện mặc định</Button>
            </div>
          </section>
        </template>
      </div>

      <aside class="mt-preview">
        <div class="mt-inbox">
          <span class="mt-inbox__dot" />
          <div>
            <small>{{ sender.from_name || "—" }} &lt;{{ sender.from_email || "…" }}&gt;</small>
            <strong>{{ preview.subject || "…" }}</strong>
          </div>
        </div>
        <iframe class="mt-frame" :srcdoc="preview.html" title="Xem trước thư" sandbox="" />
        <div class="mt-test">
          <Input v-model="testTo" placeholder="Email nhận thư thử" spellcheck="false" aria-label="Email nhận thư thử" :disabled="!manage" />
          <Button type="button" variant="outline" :disabled="!manage || testing || !testTo" @click="sendTest"><Send :size="15" /> {{ "Gửi thử" }}</Button>
        </div>
        <p class="mt-hint">Xem trước với dữ liệu mẫu (Nguyễn Văn A) và đường dẫn thật của trang.</p>
      </aside>
    </div>
  </div>
</template>
<style scoped>
.mt-page { display: grid; gap: 16px; }
.mt-top { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; }
.mt-top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.mt-top p { margin: 6px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.mt-back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.mt-layout { display: grid; grid-template-columns: minmax(0, 1fr) minmax(380px, 0.9fr); gap: 16px; align-items: start; }
.mt-left { display: grid; gap: 14px; min-width: 0; }
.mt-sections { display: grid; grid-template-columns: 1fr 1fr; gap: 4px; padding: 4px; border-radius: 12px; background: color-mix(in srgb, currentColor 6%, transparent); }
.mt-sections button { display: inline-flex; align-items: center; justify-content: center; gap: 8px; padding: 9px; border: 0; border-radius: 9px; background: transparent; color: inherit; cursor: pointer; font: inherit; font-size: .9rem; font-weight: 500; }
.mt-sections button[aria-selected="true"] { background: var(--hub-card, var(--color-neutral-primary, #fff)); box-shadow: 0 1px 3px rgba(0, 0, 0, .12); font-weight: 600; }
.mt-kinds { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 10px; }
.mt-kinds button {
  display: flex; align-items: center; gap: 10px; padding: 11px 13px; text-align: left; cursor: pointer; color: inherit;
  border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 14px; background: var(--hub-card, var(--color-neutral-primary));
}
.mt-kinds button > svg { flex: none; color: var(--hub-accent, var(--color-brand)); }
.mt-kinds button span { display: grid; gap: 1px; min-width: 0; }
.mt-kinds strong { font-size: .88rem; }
.mt-kinds small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .76rem; }
.mt-kinds button[aria-pressed="true"] { border-color: var(--hub-accent, var(--color-brand)); box-shadow: 0 0 0 3px color-mix(in srgb, var(--hub-accent, #6d4aff) 15%, transparent); }
.mt-card { display: grid; gap: 14px; }
.mt-h2 { margin: 0; font-size: 1rem; font-weight: 600; }
.mt-vars { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.mt-vars button {
  padding: 4px 10px; border-radius: 999px; cursor: pointer; font-family: ui-monospace, monospace; font-size: .78rem; color: var(--hub-accent, var(--color-brand));
  border: 1px dashed color-mix(in srgb, var(--hub-accent, #6d4aff) 45%, transparent); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent);
}
.mt-area {
  width: 100%; padding: 10px 12px; resize: vertical; font: inherit; font-size: .92rem; line-height: 1.55; color: inherit;
  border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 12px; background: transparent;
}
.mt-area:focus { outline: none; border-color: var(--hub-accent, var(--color-brand)); box-shadow: 0 0 0 3px color-mix(in srgb, var(--hub-accent, #6d4aff) 18%, transparent); }
.mt-hint { margin: -6px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .8rem; }
.mt-pair { display: grid; grid-template-columns: 12rem minmax(0, 1fr); gap: 12px; }
.mt-pair--even { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
.mt-foot { display: flex; justify-content: flex-start; padding-top: 10px; border-top: 1px solid var(--hub-line, var(--color-border-default)); }
.mt-logo { display: grid; grid-template-columns: 220px minmax(0, 1fr); gap: 16px; align-items: center; }
.mt-logo__preview { display: grid; place-items: center; height: 110px; padding: 10px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); overflow: hidden; }
.mt-logo__preview img { max-width: 100%; max-height: 90px; object-fit: contain; }
.mt-logo__preview span { color: #8a90a8; font-size: .82rem; }
.mt-logo__opts { display: grid; gap: 10px; }
.mt-seg { display: inline-flex; flex-wrap: wrap; gap: 4px; padding: 3px; border-radius: 10px; background: color-mix(in srgb, currentColor 6%, transparent); }
.mt-seg button { display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border: 0; border-radius: 8px; background: transparent; color: inherit; cursor: pointer; font: inherit; font-size: .84rem; }
.mt-seg button[aria-pressed="true"] { background: var(--hub-card, var(--color-neutral-primary, #fff)); box-shadow: 0 1px 3px rgba(0, 0, 0, .12); font-weight: 600; }
.mt-seg button:disabled { opacity: .45; cursor: not-allowed; }
.mt-upload { position: relative; justify-self: start; display: inline-flex; align-items: center; gap: 6px; padding: 7px 14px; border-radius: 999px; cursor: pointer; font-size: .84rem; border: 1px dashed var(--hub-accent, var(--color-brand)); color: var(--hub-accent, var(--color-brand)); }
.mt-upload input { position: absolute; width: 1px; height: 1px; opacity: 0; overflow: hidden; }
.mt-range { display: grid; gap: 4px; font-size: .84rem; }
.mt-range input { width: 100%; accent-color: var(--hub-accent, var(--color-brand)); }
.mt-inline { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; font-size: .86rem; }
.mt-check { display: inline-flex; align-items: center; gap: 8px; font-size: .86rem; cursor: pointer; }
.mt-check input { width: 16px; height: 16px; accent-color: var(--hub-accent, var(--color-brand)); }
.mt-colors { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 10px; }
.mt-color { display: flex; align-items: center; gap: 10px; padding: 8px 10px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); cursor: pointer; }
.mt-color input { flex: none; width: 34px; height: 34px; padding: 0; border: 0; border-radius: 8px; background: none; cursor: pointer; }
.mt-color span { display: grid; min-width: 0; }
.mt-color strong { font-size: .84rem; }
.mt-color small { font-family: ui-monospace, monospace; font-size: .74rem; color: var(--hub-muted, var(--color-body-subtle)); }
.mt-preview { position: sticky; top: calc(var(--hub-topbar-h, 88px) + 16px); display: grid; gap: 10px; }
.mt-inbox { display: flex; gap: 10px; align-items: center; padding: 12px 14px; border-radius: 14px; background: var(--hub-card, var(--color-neutral-primary)); border: 1px solid var(--hub-line, var(--color-border-default)); }
.mt-inbox__dot { flex: none; width: 10px; height: 10px; border-radius: 50%; background: var(--hub-accent, var(--color-brand)); }
.mt-inbox div { display: grid; min-width: 0; }
.mt-inbox small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .76rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mt-inbox strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mt-frame { width: 100%; height: 600px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 14px; background: #f4f6fb; }
.mt-test { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; }
@media (max-width: 1200px) { .mt-layout { grid-template-columns: minmax(0, 1fr); } .mt-preview { position: static; } }
</style>
