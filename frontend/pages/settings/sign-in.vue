<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Check, Copy, ExternalLink, Save, ShieldCheck } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type ProviderView = { enabled: boolean; client_id: string; has_secret: boolean; tenant?: string; verify?: string; allowed_domains: string[]; redirect_uri: string; ready: boolean }
type Settings = { public_url: string; google: ProviderView; microsoft: ProviderView; zalo?: ProviderView }
type Name = "google" | "microsoft" | "zalo"
const names = ["google", "microsoft", "zalo"] as const
const labels: Record<Name, string> = { google: "Google", microsoft: "Microsoft", zalo: "Zalo" }

const { can } = useAccess()
const manage = computed(() => can("settings.manage"))
const client = useQueryClient()
const key = ["/api/v1/tenant/sign-in-settings"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Settings }>("/api/v1/tenant/sign-in-settings") })

// The public address is where the browser is right now; the redirect URIs are built from it.
const origin = import.meta.client ? window.location.origin : ""
// Google asks for the registrable domain (app.3rdvn.io.vn → 3rdvn.io.vn).
const authorizedDomain = import.meta.client ? window.location.hostname.split(".").slice(-3).join(".") : ""
const redirect = (name: Name) => `${origin}/api/v1/auth/oauth/${name}/callback`

const form = reactive({
  google: { enabled: false, client_id: "", secret: "", has_secret: false, ready: false, domains: "" },
  microsoft: { enabled: false, client_id: "", secret: "", has_secret: false, ready: false, domains: "", audience: "common", tenant_id: "" },
  zalo: { enabled: false, client_id: "", secret: "", has_secret: false, ready: false, domains: "", verify: "" },
})
const audiences = [
  { value: "common", label: "Mọi tài khoản Microsoft (cá nhân và công ty)" },
  { value: "consumers", label: "Chỉ tài khoản cá nhân (Outlook, Hotmail)" },
  { value: "organizations", label: "Chỉ tài khoản công ty / trường học" },
  { value: "single", label: "Chỉ một công ty (nhập Tenant ID)" },
]
function load(s?: Settings) {
  if (!s) return
  for (const name of names) {
    if (!s[name]) continue
    Object.assign(form[name], {
      enabled: s[name].enabled, client_id: s[name].client_id, has_secret: s[name].has_secret, ready: s[name].ready, secret: "",
      domains: (s[name].allowed_domains || []).join(", "),
    })
  }
  const t = s.microsoft.tenant || "common"
  form.microsoft.audience = ["common", "consumers", "organizations"].includes(t) ? t : "single"
  form.microsoft.tenant_id = form.microsoft.audience === "single" ? t : ""
  form.zalo.verify = s.zalo?.verify || ""
}
watch(() => query.data.value?.data, load, { immediate: true })

const saving = ref(false)
async function save() {
  saving.value = true
  try {
    const patch = (name: Name) => ({
      enabled: form[name].enabled,
      client_id: form[name].client_id,
      allowed_domains: form[name].domains.split(/[\s,;]+/).map((d) => d.trim()).filter(Boolean),
      ...(form[name].secret ? { client_secret: form[name].secret } : {}),
    })
    const res = await api<{ data: Settings }>("/api/v1/tenant/sign-in-settings", {
      method: "PUT",
      body: {
        public_url: origin,
        google: patch("google"),
        microsoft: { ...patch("microsoft"), tenant: form.microsoft.audience === "single" ? form.microsoft.tenant_id.trim() : form.microsoft.audience },
        zalo: { ...patch("zalo"), allowed_domains: [], verify: form.zalo.verify.trim() },
      },
    })
    client.setQueryData(key, res)
    client.invalidateQueries({ queryKey: ["/api/v1/auth/oauth/providers"] })
    toast({ tone: "success", title: "Đã lưu thiết lập đăng nhập" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
async function clearSecret(name: Name) {
  saving.value = true
  try {
    const s = query.data.value?.data
    const res = await api<{ data: Settings }>("/api/v1/tenant/sign-in-settings", {
      method: "PUT",
      body: {
        public_url: origin,
        google: { enabled: s?.google.enabled, client_id: s?.google.client_id, ...(name === "google" ? { client_secret: "" } : {}) },
        microsoft: { enabled: s?.microsoft.enabled, client_id: s?.microsoft.client_id, tenant: s?.microsoft.tenant, ...(name === "microsoft" ? { client_secret: "" } : {}) },
        zalo: { enabled: s?.zalo?.enabled ?? false, client_id: s?.zalo?.client_id ?? "", ...(name === "zalo" ? { client_secret: "" } : {}) },
      },
    })
    client.setQueryData(key, res)
    client.invalidateQueries({ queryKey: ["/api/v1/auth/oauth/providers"] })
    toast({ tone: "success", title: "Đã xóa secret" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  } finally {
    saving.value = false
  }
}

const copied = ref("")
async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = text
    setTimeout(() => (copied.value = copied.value === text ? "" : copied.value), 1600)
  } catch {
    toast({ tone: "error", title: "Không chép được, hãy bôi đen và chép tay" })
  }
}
const guide = ref<Name>("google")
function status(name: Name) {
  const f = form[name]
  if (f.ready) return { tone: "on", text: "Đang bật" }
  if (f.client_id || f.has_secret) return { tone: "half", text: f.enabled ? "Thiếu thông tin" : "Đang tắt" }
  return { tone: "off", text: "Chưa thiết lập" }
}
</script>
<template>
  <div class="sso-page">
    <PhoneHead title="Đăng nhập Google, Microsoft, Zalo" />
    <div class="sso-top">
      <div>
        <NuxtLink to="/setting" class="sso-back">← Cài đặt</NuxtLink>
        <h1>Đăng nhập Google, Microsoft và Zalo</h1>
        <p>Cả ba đều miễn phí. Làm theo hướng dẫn bên phải, dán mã vào đây rồi bấm Lưu.</p>
      </div>
      <Button type="button" :disabled="!manage || saving" @click="save"><Save :size="15" /> {{ "Lưu" }}</Button>
    </div>

    <LoadingState v-if="query.isPending.value" />
    <div v-else class="sso-layout">
      <div class="sso-main">
        <section v-for="name in names" :key="name" class="nova-card sso-card">
          <header class="sso-card__head">
            <span class="sso-logo">
              <svg v-if="name === 'google'" viewBox="0 0 48 48" width="22" height="22" aria-hidden="true">
                <path fill="#FFC107" d="M43.6 20.5H42V20H24v8h11.3C33.7 32.7 29.2 36 24 36c-6.6 0-12-5.4-12-12s5.4-12 12-12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 12.9 4 4 12.9 4 24s8.9 20 20 20 20-8.9 20-20c0-1.3-.1-2.4-.4-3.5z" />
                <path fill="#FF3D00" d="m6.3 14.7 6.6 4.8C14.7 15.1 19 12 24 12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 16.3 4 9.7 8.3 6.3 14.7z" />
                <path fill="#4CAF50" d="M24 44c5.2 0 9.9-2 13.4-5.2l-6.2-5.2C29.2 35.1 26.7 36 24 36c-5.2 0-9.6-3.3-11.3-8l-6.5 5C9.5 39.6 16.2 44 24 44z" />
                <path fill="#1976D2" d="M43.6 20.5H42V20H24v8h11.3c-.8 2.2-2.2 4.2-4.1 5.6l6.2 5.2C37 39.2 44 34 44 24c0-1.3-.1-2.4-.4-3.5z" />
              </svg>
              <svg v-else-if="name === 'zalo'" viewBox="0 0 48 48" width="26" height="26" aria-hidden="true">
                <rect width="48" height="48" rx="12" fill="#0068FF" />
                <text x="24" y="29.5" text-anchor="middle" font-family="Arial, Helvetica, sans-serif" font-weight="700" font-size="14" fill="#fff">Zalo</text>
              </svg>
              <svg v-else viewBox="0 0 21 21" width="20" height="20" aria-hidden="true">
                <rect x="1" y="1" width="9" height="9" fill="#F25022" /><rect x="11" y="1" width="9" height="9" fill="#7FBA00" />
                <rect x="1" y="11" width="9" height="9" fill="#00A4EF" /><rect x="11" y="11" width="9" height="9" fill="#FFB900" />
              </svg>
            </span>
            <div class="sso-card__title">
              <h2>{{ labels[name] }}</h2>
              <span class="sso-status" :class="`sso-status--${status(name).tone}`">{{ status(name).text }}</span>
            </div>
            <button
              type="button"
              role="switch"
              class="sso-switch"
              :aria-checked="form[name].enabled"
              :aria-label="`Bật đăng nhập ${labels[name]}`"
              :disabled="!manage"
              @click="form[name].enabled = !form[name].enabled"
            ><span /></button>
          </header>

          <div class="sso-uri">
            <span class="sso-uri__label">{{ name === "zalo" ? "Callback URL — dán vào Zalo for Developers" : `Redirect URI — dán vào ${name === "google" ? "Google Cloud" : "Microsoft Entra"}` }}</span>
            <div class="sso-uri__row">
              <code>{{ redirect(name) }}</code>
              <button type="button" class="sso-copy" @click="copy(redirect(name))">
                <component :is="copied === redirect(name) ? Check : Copy" :size="15" /> {{ copied === redirect(name) ? "Đã chép" : "Chép" }}
              </button>
            </div>
          </div>

          <div class="sso-fields">
            <Field :label="{ google: 'Client ID', microsoft: 'Application (client) ID', zalo: 'ID ứng dụng (App ID)' }[name]">
              <Input v-model="form[name].client_id" :placeholder="{ google: '…apps.googleusercontent.com', microsoft: 'xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx', zalo: 'Dãy số, ví dụ 1234567890123456789' }[name]" spellcheck="false" autocomplete="off" :disabled="!manage" />
            </Field>
            <Field :label="{ google: 'Client secret', microsoft: 'Client secret (cột Value)', zalo: 'Khóa bí mật của ứng dụng' }[name]">
              <div class="sso-secret">
                <Input
                  v-model="form[name].secret"
                  type="password"
                  autocomplete="new-password"
                  :placeholder="form[name].has_secret ? 'Đã lưu. Để trống nếu giữ nguyên' : 'Dán secret vào đây'"
                  :disabled="!manage"
                />
                <button v-if="form[name].has_secret" type="button" class="sso-clear" :disabled="!manage || saving" @click="clearSecret(name)">Xóa</button>
              </div>
            </Field>
            <Field v-if="name === 'zalo'" label="Mã xác thực tên miền (không bắt buộc)" class="sso-span">
              <Input v-model="form.zalo.verify" placeholder="Dán tên file Zalo đưa, ví dụ zalo_verifierABC123.html" spellcheck="false" :disabled="!manage" />
            </Field>
            <p v-if="name === 'zalo' && form.zalo.verify" class="sso-note sso-span">Sau khi Lưu, Zalo đọc được file tại <code>{{ origin }}/zalo_verifier{{ form.zalo.verify.replace(/^zalo_verifier/, "").replace(/\.html$/, "") }}.html</code>, rồi anh bấm <b>Xác thực</b> bên Zalo.</p>
            <Field v-if="name !== 'zalo'" label="Chỉ nhận email thuộc tên miền" class="sso-span">
              <Input v-model="form[name].domains" :placeholder="name === 'microsoft' ? '3rd-vn.io.vn' : 'Để trống để nhận mọi email'" spellcheck="false" :disabled="!manage" />
            </Field>
            <template v-if="name === 'microsoft'">
              <Field label="Loại tài khoản được đăng nhập">
                <Select v-model="form.microsoft.audience" :options="audiences" placeholder="" :disabled="!manage" />
              </Field>
              <Field v-if="form.microsoft.audience === 'single'" label="Directory (tenant) ID">
                <Input v-model="form.microsoft.tenant_id" placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" spellcheck="false" :disabled="!manage" />
              </Field>
            </template>
          </div>
        </section>

        <section class="nova-card sso-rules">
          <ShieldCheck :size="20" />
          <div>
            <h2>Ai được vào</h2>
            <ul>
              <li>Bấm Google/Microsoft: email <b>đã có tài khoản</b> thì vào thẳng; email <b>chưa có</b> thì chuyển sang bước tạo tài khoản với email đó (điền họ tên, số điện thoại, mã giới thiệu), xong là vào hệ thống. Cần bật <b>Đăng ký tài khoản</b>.</li>
              <li><b>Google:</b> nhận mọi tài khoản Google đã xác minh email.</li>
              <li><b>Microsoft:</b> chỉ nhận tài khoản trong tổ chức và tên miền đã cấu hình (hiện là <b>3rd-vn.io.vn</b>).</li>
              <li>Tài khoản tạo bằng Google/Microsoft không có mật khẩu; muốn đăng nhập bằng email thì dùng <b>Quên mật khẩu</b> để đặt.</li>
              <li><b>Zalo:</b> Zalo không cho web biết email hay số điện thoại, nên mỗi người phải vào <b>Tài khoản → Đăng nhập liên kết → Zalo</b> để nối một lần; sau đó bấm nút Zalo là vào. Số điện thoại sẽ lấy được khi làm Zalo Mini App.</li>
              <li>Đăng nhập bằng mật khẩu vẫn dùng được như cũ.</li>
            </ul>
          </div>
        </section>
      </div>

      <aside class="nova-card sso-guide">
        <div class="sso-tabs" role="tablist">
          <button type="button" role="tab" :aria-selected="guide === 'google'" @click="guide = 'google'">Hướng dẫn Google</button>
          <button type="button" role="tab" :aria-selected="guide === 'microsoft'" @click="guide = 'microsoft'">Hướng dẫn Microsoft</button>
          <button type="button" role="tab" :aria-selected="guide === 'zalo'" @click="guide = 'zalo'">Hướng dẫn Zalo</button>
        </div>
        <ol v-if="guide === 'google'" class="sso-steps">
          <li>
            Mở <a href="https://console.cloud.google.com/" target="_blank" rel="noopener">Google Cloud Console <ExternalLink :size="12" /></a>, đăng nhập bằng Gmail. Bấm chọn project ở thanh trên → <b>New project</b>, đặt tên (ví dụ "3RDHub Vietnam") → Create.
          </li>
          <li>
            Vào menu <b>APIs &amp; Services → OAuth consent screen</b> (bản mới tên là <b>Google Auth Platform</b>) → <b>Get started</b>. Điền tên app, email hỗ trợ, chọn <b>External</b>, điền email liên hệ → Create.
          </li>
          <li>
            Trong <b>Branding</b>, thêm <b>Authorized domain</b>: <code>{{ authorizedDomain }}</code>. Chỉ cần quyền mặc định <i>email, profile, openid</i>, nên Google không bắt xét duyệt.
          </li>
          <li>
            Vào <b>Audience</b> → bấm <b>Publish app</b> để chuyển sang <b>In production</b>. Nếu để <i>Testing</i> thì chỉ những email trong danh sách Test users đăng nhập được.
          </li>
          <li>
            Vào <b>Clients</b> → <b>Create client</b> → loại <b>Web application</b>.
            <ul>
              <li>Authorized JavaScript origins: <code>{{ origin }}</code></li>
              <li>Authorized redirect URIs: bấm <b>Chép</b> ở thẻ Google bên trái rồi dán vào.</li>
            </ul>
          </li>
          <li>Bấm Create. Chép <b>Client ID</b> và <b>Client secret</b> dán vào thẻ Google, gạt công tắc bật, bấm <b>Lưu</b>.</li>
          <li>Đăng xuất và thử nút <b>Google</b> ở trang đăng nhập.</li>
        </ol>
        <ol v-else-if="guide === 'zalo'" class="sso-steps">
          <li>
            Mở <a href="https://developers.zalo.me/" target="_blank" rel="noopener">Zalo for Developers <ExternalLink :size="12" /></a>, đăng nhập bằng Zalo của anh (quét QR). Lần đầu Zalo hỏi thông tin nhà phát triển, điền cho xong.
          </li>
          <li>Bấm <b>Tạo ứng dụng mới</b> (Create App): tên hiển thị "3RDHub Vietnam", danh mục, mô tả ngắn → Tạo.</li>
          <li>
            Vào <b>Cài đặt</b> của ứng dụng → <b>Xác thực tên miền</b> (Domain verification): nhập <code>{{ origin.replace(/^https?:\/\//, "") }}</code>, chọn cách <b>tải file HTML</b>. Zalo đưa một file tên kiểu <code>zalo_verifierXXXX.html</code>: chép <b>tên file đó</b> dán vào ô "Mã xác thực tên miền" ở thẻ Zalo bên trái → <b>Lưu</b> → quay lại Zalo bấm <b>Xác thực</b>.
          </li>
          <li>
            Vào <b>Sản phẩm → Đăng nhập (Social API)</b> → bật lên. Ở <b>Home URL</b> điền <code>{{ origin }}</code>; ở <b>Callback URL</b> bấm <b>Chép</b> ở thẻ Zalo bên trái rồi dán vào → Lưu.
          </li>
          <li>Ở trang <b>Tổng quan</b> của ứng dụng: chép <b>ID ứng dụng</b> và <b>Khóa bí mật của ứng dụng</b> (bấm Hiện) dán vào thẻ Zalo.</li>
          <li>
            Chuyển trạng thái ứng dụng sang <b>Kích hoạt</b> (Live). Khi còn ở chế độ phát triển, chỉ tài khoản Zalo được thêm làm <b>Người thử nghiệm</b> mới đăng nhập được.
          </li>
          <li>Gạt công tắc bật, bấm <b>Lưu</b>. Rồi vào <b>Tài khoản → Đăng nhập liên kết → Zalo → Liên kết</b>; từ lần sau bấm nút <b>Zalo</b> ở trang đăng nhập là vào.</li>
        </ol>
        <ol v-else class="sso-steps">
          <li>
            Mở <a href="https://entra.microsoft.com/" target="_blank" rel="noopener">Microsoft Entra admin center <ExternalLink :size="12" /></a> và đăng nhập. Đăng ký app là miễn phí. Nếu Microsoft yêu cầu tạo tài khoản Azure, chọn gói <b>Free</b>; có thể phải xác minh thẻ nhưng việc đăng ký app không bị tính tiền.
          </li>
          <li>Vào <b>Applications → App registrations → New registration</b>. Đặt tên (ví dụ "3RDHub Vietnam").</li>
          <li>
            <b>Supported account types</b>: chọn <i>Accounts in any organizational directory and personal Microsoft accounts</i>. Nó ứng với lựa chọn "Mọi tài khoản Microsoft" ở đây.
          </li>
          <li><b>Redirect URI</b>: chọn nền tảng <b>Web</b>, bấm <b>Chép</b> ở thẻ Microsoft bên trái rồi dán vào → <b>Register</b>.</li>
          <li>Ở trang Overview, chép <b>Application (client) ID</b> dán vào thẻ Microsoft.</li>
          <li>
            Vào <b>Certificates &amp; secrets → New client secret</b>, chọn thời hạn (tối đa 24 tháng) → Add. Chép ngay cột <b>Value</b>, không phải <i>Secret ID</i>, dán vào ô Client secret. Nhớ tạo secret mới trước khi hết hạn.
          </li>
          <li>
            Không bắt buộc: vào <b>Token configuration → Add optional claim → ID → email</b> để tài khoản công ty có email đầy đủ.
          </li>
          <li>Gạt công tắc bật, bấm <b>Lưu</b>, rồi thử nút <b>Microsoft</b> ở trang đăng nhập.</li>
        </ol>
      </aside>
    </div>
  </div>
</template>
<style scoped>
.sso-page { display: grid; gap: 16px; }
.sso-top { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; }
.sso-top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.sso-top p { margin: 6px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.sso-back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.sso-layout { display: grid; grid-template-columns: minmax(0, 1fr) minmax(320px, 420px); gap: 16px; align-items: start; }
.sso-main { display: grid; gap: 16px; }
.sso-card { display: grid; gap: 16px; }
.sso-card__head { display: flex; align-items: center; gap: 14px; }
.sso-logo { display: grid; place-items: center; width: 44px; height: 44px; border-radius: 12px; background: #fff; border: 1px solid var(--hub-line, var(--color-border-default)); }
.sso-card__title { display: grid; gap: 3px; }
.sso-card__title h2 { margin: 0; font-size: 1.1rem; font-weight: 600; }
.sso-status { justify-self: start; padding: 2px 9px; border-radius: 999px; font-size: .75rem; font-weight: 600; }
.sso-status--on { background: rgba(22, 163, 74, .12); color: #16a34a; }
.sso-status--half { background: rgba(217, 119, 6, .13); color: #d97706; }
.sso-status--off { background: color-mix(in srgb, currentColor 8%, transparent); color: var(--hub-muted, var(--color-body-subtle)); }
.sso-switch {
  position: relative; margin-left: auto; width: 46px; height: 26px; border: 0; border-radius: 999px; cursor: pointer;
  background: color-mix(in srgb, currentColor 18%, transparent); transition: background-color .2s ease;
}
.sso-switch span { position: absolute; top: 3px; left: 3px; width: 20px; height: 20px; border-radius: 50%; background: #fff; box-shadow: 0 1px 3px rgba(0, 0, 0, .25); transition: transform .2s cubic-bezier(.3, .7, .3, 1); }
.sso-switch[aria-checked="true"] { background: var(--hub-accent, var(--color-brand)); }
.sso-switch[aria-checked="true"] span { transform: translateX(20px); }
.sso-switch:disabled { opacity: .5; cursor: not-allowed; }
.sso-uri { display: grid; gap: 6px; padding: 12px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent); border: 1px dashed color-mix(in srgb, var(--hub-accent, #6d4aff) 35%, transparent); }
.sso-uri__label { font-size: .78rem; color: var(--hub-muted, var(--color-body-subtle)); }
.sso-uri__row { display: flex; align-items: center; gap: 10px; }
.sso-uri code { flex: 1; min-width: 0; overflow-wrap: anywhere; font-size: .86rem; }
.sso-copy, .sso-clear {
  flex: none; display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border-radius: 999px; cursor: pointer; font-size: .82rem;
  border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-card, var(--color-neutral-primary)); color: inherit;
  transition: border-color .15s ease;
}
.sso-copy:hover, .sso-clear:hover:not(:disabled) { border-color: var(--hub-accent, var(--color-brand)); }
.sso-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 16px; }
.sso-span { grid-column: 1 / -1; }
.sso-note { margin: 0; font-size: .84rem; color: var(--hub-muted, var(--color-body-subtle)); }
.sso-secret { display: flex; gap: 8px; align-items: center; }
.sso-rules { display: flex; gap: 14px; align-items: flex-start; }
.sso-rules > svg { flex: none; margin-top: 2px; color: var(--hub-accent, var(--color-brand)); }
.sso-rules h2 { margin: 0; font-size: 1rem; font-weight: 600; }
.sso-rules ul { display: grid; gap: 6px; margin: 8px 0 0; padding-left: 18px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; line-height: 1.55; }
.sso-guide { position: sticky; top: calc(var(--hub-topbar-h, 88px) + 16px); display: grid; gap: 14px; }
.sso-tabs { display: grid; grid-template-columns: 1fr 1fr; gap: 4px; padding: 4px; border-radius: 12px; background: color-mix(in srgb, currentColor 6%, transparent); }
.sso-tabs button { padding: 8px; border: 0; border-radius: 9px; background: transparent; color: inherit; cursor: pointer; font-size: .86rem; font-weight: 500; transition: background-color .15s ease; }
.sso-tabs button[aria-selected="true"] { background: var(--hub-card, var(--color-neutral-primary, #fff)); box-shadow: 0 1px 3px rgba(0, 0, 0, .12); font-weight: 600; }
.sso-steps { display: grid; gap: 12px; margin: 0; padding: 0; list-style: none; counter-reset: step; font-size: .88rem; line-height: 1.55; }
.sso-steps > li { position: relative; padding-left: 36px; counter-increment: step; }
.sso-steps > li::before {
  content: counter(step); position: absolute; left: 0; top: 0; display: grid; place-items: center; width: 24px; height: 24px; border-radius: 50%;
  background: var(--hub-accent, var(--color-brand)); color: #fff; font-size: .75rem; font-weight: 700;
}
.sso-steps ul { margin: 6px 0 0; padding-left: 16px; display: grid; gap: 4px; }
.sso-steps code { padding: 1px 6px; border-radius: 6px; background: color-mix(in srgb, currentColor 8%, transparent); font-size: .82rem; overflow-wrap: anywhere; }
.sso-steps a { display: inline-flex; align-items: center; gap: 3px; color: var(--hub-accent, var(--color-brand)); font-weight: 600; }
@media (max-width: 1200px) { .sso-layout { grid-template-columns: minmax(0, 1fr); } .sso-guide { position: static; } }
@media (max-width: 760px) { .sso-fields { grid-template-columns: minmax(0, 1fr); } }
</style>
