<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { MailCheck, Save, UserPlus } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type View = {
  enabled: boolean
  this_tenant: boolean
  public_url: string
  ready: boolean
  smtp_host: string
  smtp_port: number
  smtp_security: string
  smtp_username: string
  smtp_has_password: boolean
  from_email: string
  from_name: string
}
const { can } = useAccess()
const { feature } = useFeatures()
// Thưởng mời CTV (owner, 2026-11-07): with it on, every member's code is accepted, not only TeamLead / AM.
const anyMemberRefers = computed(() => feature("moi_ctv_thuong"))
const manage = computed(() => can("settings.manage"))
const client = useQueryClient()
const key = ["/api/v1/tenant/signup-settings"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: View }>("/api/v1/tenant/signup-settings") })
const origin = import.meta.client ? window.location.origin : ""

const form = reactive({ enabled: false })
watch(() => query.data.value?.data, (v) => {
  if (v) form.enabled = v.enabled
}, { immediate: true })

const saving = ref(false)
async function save() {
  saving.value = true
  try {
    const res = await api<{ data: View }>("/api/v1/tenant/signup-settings", {
      method: "PUT",
      body: {
        enabled: form.enabled, public_url: origin, // the sender itself is managed on Settings → Gửi mail
      },
    })
    client.setQueryData(key, res)
    client.invalidateQueries({ queryKey: ["/api/v1/auth/signup"] })
    toast({ tone: "success", title: "Đã lưu thiết lập đăng ký" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}

const statusLine = computed(() => {
  const v = query.data.value?.data
  if (!v) return { tone: "off", text: "" }
  if (v.ready) return { tone: "on", text: "Đang mở đăng ký" }
  if (v.enabled) return { tone: "half", text: "Đã bật nhưng thiếu cấu hình gửi mail" }
  return { tone: "off", text: "Đang tắt" }
})
</script>
<template>
  <div class="su-page">
    <PhoneHead title="Đăng ký tài khoản" />
    <div class="su-top">
      <div>
        <NuxtLink to="/setting" class="su-back">← Cài đặt</NuxtLink>
        <h1>Đăng ký tài khoản</h1>
        <p>Người lạ tự tạo tài khoản ở trang đăng nhập. Họ phải bấm link xác nhận gửi tới email thì tài khoản mới được tạo.</p>
      </div>
      <Button type="button" :disabled="!manage || saving" @click="save"><Save :size="15" /> {{ "Lưu" }}</Button>
    </div>

    <LoadingState v-if="query.isPending.value" />
    <div v-else class="su-layout">
      <div class="su-main">
        <section class="nova-card su-card">
          <header class="su-head">
            <span class="su-icon"><UserPlus :size="20" /></span>
            <div class="su-title">
              <h2>Mở đăng ký</h2>
              <span class="su-status" :class="`su-status--${statusLine.tone}`">{{ statusLine.text }}</span>
            </div>
            <button type="button" role="switch" class="su-switch" :aria-checked="form.enabled" aria-label="Mở đăng ký" :disabled="!manage" @click="form.enabled = !form.enabled"><span /></button>
          </header>
          <ul class="su-facts">
            <li>Người đăng ký mới vào doanh nghiệp này với vai trò <b>Publisher</b>. Admin đổi vai trò sau ở Phân quyền.</li>
            <li v-if="anyMemberRefers">Mã giới thiệu không bắt buộc. Mã của mọi thành viên (Publisher, DSA, TSA, TeamLead, AM, HOD) đều được chấp nhận. Người mời là TeamLead hoặc AM thì người đó quản lý người mới; người mời là Publisher, DSA hoặc TSA thì quản lý của người mời quản lý; người mời là HOD hoặc chưa có quản lý thì admin gán sau. Người được mời định danh xong và có đơn giải ngân đầu tiên thì người mời được lên 1 đơn chiến dịch <b>Mời CTV</b>. Admin đặt mã nhân viên ở <b>Phân quyền → Theo người dùng</b>.</li>
            <li v-else>Mã giới thiệu không bắt buộc. Chỉ mã của <b>TeamLead</b> hoặc <b>AM</b> được chấp nhận; người nhập mã sẽ do người đó quản lý. Admin đặt mã nhân viên ở <b>Phân quyền → Theo người dùng</b>.</li>
            <li>Link xác nhận có hiệu lực 24 giờ. Chưa xác nhận thì chưa có tài khoản, không đăng nhập được.</li>
            <li v-if="query.data.value?.data && !query.data.value.data.this_tenant" class="su-warn">Đăng ký đang gắn với một doanh nghiệp khác. Bấm Lưu ở đây sẽ chuyển người đăng ký mới về doanh nghiệp này.</li>
          </ul>
        </section>

        <section class="nova-card su-card">
          <header class="su-head">
            <span class="su-icon"><MailCheck :size="20" /></span>
            <div class="su-title"><h2>Gửi mail</h2><span class="su-sub">Thư xác nhận đăng ký đi qua kênh gửi đã chọn ở trang Gửi mail</span></div>
          </header>
          <p class="su-note">
            <template v-if="query.data.value?.data.from_email">Kênh Chính đang gửi từ <b>{{ query.data.value.data.from_email }}</b>.</template>
            <template v-else>Chưa cấu hình kênh gửi mail nên chưa mở đăng ký được.</template>
            Cấu hình SMTP / Brevo API, thêm kênh và chọn loại thư gửi qua kênh nào ở <NuxtLink to="/setting/mail"><b>Cài đặt → Gửi mail</b></NuxtLink>.
          </p>
        </section>
      </div>

    </div>
    <EkycSettingsCard />
  </div>
</template>
<style scoped>
.su-page { display: grid; gap: 16px; }
.su-top { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; }
.su-top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.su-top p { margin: 6px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.su-back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.su-layout { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; align-items: start; }
.su-main { display: grid; gap: 16px; }
.su-card { display: grid; gap: 16px; }
.su-head { display: flex; align-items: center; gap: 14px; }
.su-icon { display: grid; place-items: center; width: 44px; height: 44px; border-radius: 12px; color: var(--hub-accent, var(--color-brand)); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); }
.su-title { display: grid; gap: 3px; }
.su-title h2 { margin: 0; font-size: 1.1rem; font-weight: 600; }
.su-sub { color: var(--hub-muted, var(--color-body-subtle)); font-size: .84rem; }
.su-status { justify-self: start; padding: 2px 9px; border-radius: 999px; font-size: .75rem; font-weight: 600; }
.su-status--on { background: rgba(22, 163, 74, .12); color: #16a34a; }
.su-status--half { background: rgba(217, 119, 6, .13); color: #d97706; }
.su-status--off { background: color-mix(in srgb, currentColor 8%, transparent); color: var(--hub-muted, var(--color-body-subtle)); }
.su-switch { position: relative; margin-left: auto; width: 46px; height: 26px; border: 0; border-radius: 999px; cursor: pointer; background: color-mix(in srgb, currentColor 18%, transparent); transition: background-color .2s ease; }
.su-switch span { position: absolute; top: 3px; left: 3px; width: 20px; height: 20px; border-radius: 50%; background: #fff; box-shadow: 0 1px 3px rgba(0, 0, 0, .25); transition: transform .2s cubic-bezier(.3, .7, .3, 1); }
.su-switch[aria-checked="true"] { background: var(--hub-accent, var(--color-brand)); }
.su-switch[aria-checked="true"] span { transform: translateX(20px); }
.su-switch:disabled { opacity: .5; cursor: not-allowed; }
.su-facts { display: grid; gap: 6px; margin: 0; padding-left: 18px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; line-height: 1.55; }
.su-warn { color: #d97706; }
.su-presets { display: flex; gap: 8px; }
.su-presets button { padding: 7px 16px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; cursor: pointer; font-size: .86rem; transition: border-color .15s ease, background-color .15s ease; }
.su-presets button:hover:not(:disabled) { border-color: var(--hub-accent, var(--color-brand)); }
.su-presets button[aria-pressed="true"] { border-color: var(--hub-accent, var(--color-brand)); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); font-weight: 600; }
.su-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 16px; }
.su-pair { display: grid; grid-template-columns: 7rem minmax(0, 1fr); gap: 12px; }
.su-test { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 10px; padding-top: 14px; border-top: 1px solid var(--hub-line, var(--color-border-default)); }
.su-note { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .82rem; line-height: 1.5; }
.su-result { margin: 0; padding: 10px 12px; border-radius: 10px; background: rgba(22, 163, 74, .1); color: #15803d; font-size: .86rem; overflow-wrap: anywhere; }
.su-result--bad { background: rgba(220, 38, 38, .08); color: #dc2626; }
.su-guide { position: sticky; top: calc(var(--hub-topbar-h, 88px) + 16px); display: grid; gap: 12px; }
.su-guide h2 { margin: 0; font-size: 1.05rem; font-weight: 600; }
.su-tabs { display: grid; grid-template-columns: repeat(4, 1fr); gap: 4px; padding: 4px; border-radius: 12px; background: color-mix(in srgb, currentColor 6%, transparent); }
.su-tabs button { padding: 8px; border: 0; border-radius: 9px; background: transparent; color: inherit; cursor: pointer; font-size: .86rem; font-weight: 500; }
.su-tabs button[aria-selected="true"] { background: var(--hub-card, var(--color-neutral-primary, #fff)); box-shadow: 0 1px 3px rgba(0, 0, 0, .12); font-weight: 600; }
.su-lead { margin: 0; font-size: .9rem; line-height: 1.55; }
.su-steps { display: grid; gap: 10px; margin: 0; padding: 0; list-style: none; counter-reset: step; font-size: .88rem; line-height: 1.55; }
.su-steps > li { position: relative; padding-left: 34px; counter-increment: step; }
.su-steps > li::before { content: counter(step); position: absolute; left: 0; top: 0; display: grid; place-items: center; width: 24px; height: 24px; border-radius: 50%; background: var(--hub-accent, var(--color-brand)); color: #fff; font-size: .75rem; font-weight: 700; }
.su-steps--plain > li::before { content: "•"; background: transparent; color: var(--hub-accent, var(--color-brand)); font-size: 1.1rem; }
.su-steps code { padding: 1px 6px; border-radius: 6px; background: color-mix(in srgb, currentColor 8%, transparent); font-size: .82rem; }
.su-steps a { display: inline-flex; align-items: center; gap: 3px; color: var(--hub-accent, var(--color-brand)); font-weight: 600; overflow-wrap: anywhere; }
@media (max-width: 1200px) { .su-layout { grid-template-columns: minmax(0, 1fr); } .su-guide { position: static; } }
@media (max-width: 760px) { .su-fields { grid-template-columns: minmax(0, 1fr); } }
</style>
