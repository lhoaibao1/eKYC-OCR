<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Check, ShieldCheck, BadgeCheck } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"

// Landing form (owner, 2026-10-09; approved concept A "banner + form cạnh nhau"): a member's link on Lotte DS /
// SFinance TSA opens this page instead of the partner's site. Computer: the campaign banner (whole, never cropped)
// and three steps on the left, the form on the right. Phone: banner full width, the form card right under it.
// The accent is the campaign's colour from its project config. The server records the form as a lead of this
// visit (its link and member). No sign-in; one form per visit.
definePageMeta({ layout: false })
const route = useRoute()
const click = computed(() => String(route.params.click ?? ""))
const look = useAppearance()
const brand = computed(() => look.data.value?.data.product_name || "3RDHub Vietnam")
const logo = computed(() => look.data.value?.data.sidebar_logo_url || look.data.value?.data.logo_url || "")
type Form = { campaign_name: string; banner_url: string; color: string; sent: boolean; form?: string; min_age?: number; data_url?: string; issue_places?: { value: string; label: string }[] }
const info = useQuery({ queryKey: computed(() => ["/api/v1/intake", click.value]), queryFn: () => api<{ data: Form }>(`/api/v1/intake/${click.value}`), retry: false })
const data = computed(() => info.data.value?.data)
const missing = computed(() => Boolean(info.error.value))
const partner = computed(() => (data.value?.campaign_name ?? "").split(" - ")[0]!.trim())
const accent = computed(() => data.value?.color || "#7b4dff")
useHead({
  title: computed(() => (partner.value ? `Đăng ký tư vấn khoản vay · ${partner.value}` : "Đăng ký tư vấn khoản vay")),
  meta: [{ name: "robots", content: "noindex" }],
})
const provinces = useProvinces()
const kinds = [
  { value: "salary", label: "Có lương" },
  { value: "freelance", label: "Làm tự do" },
  { value: "insurance", label: "Có BHNT" },
]
// MAFC ID Card (owner, 2026-10-11): its own fields (issue date / place, no customer group / province / term), 22 full
// years old, and three confirmations instead of one.
const mafc = computed(() => data.value?.form === "mafc")
const minAge = computed(() => data.value?.min_age ?? 22)
const steps = computed(() => mafc.value
  ? [
      { t: "Đồng ý chia sẻ dữ liệu", d: "Tại dulieucanhan.mafc.vn" },
      { t: "Tải app My Finance", d: "Đăng ký và xác thực NFC" },
      { t: "Điền thông tin", d: "Nhân viên gọi lại tư vấn" },
    ]
  : [
      { t: "Điền thông tin", d: "Khoảng 1 phút" },
      { t: "Nhân viên gọi lại", d: "Tư vấn gói vay phù hợp" },
      { t: "Hoàn tất hồ sơ", d: "Theo hướng dẫn của nhân viên" },
    ])
const form = reactive({ full_name: "", dob: "", id_number: "", phone: "", customer_type: "", province: "", loan_amount: "", loan_term: "", id_issue_date: "", id_issue_place: "" })
const consent = ref(false)
const consents = reactive({ data: false, app: false, call: false })
const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`
const todayISO = iso(new Date())
const latestDob = computed(() => { const d = new Date(); d.setFullYear(d.getFullYear() - minAge.value); return iso(d) })
const sending = ref(false)
const error = ref("")
const done = ref(false)
const digits = (v: string) => v.replace(/\D/g, "")
const amount = computed(() => Number(digits(form.loan_amount)) || 0)
function formatAmount() {
  form.loan_amount = amount.value ? amount.value.toLocaleString("vi-VN") : ""
}
async function submit() {
  error.value = ""
  if (mafc.value) {
    if (form.dob && form.dob > latestDob.value) return (error.value = `Bạn cần đủ ${minAge.value} tuổi (tính đủ ngày, tháng, năm sinh)`)
    if (!form.id_issue_place) return (error.value = "Chọn nơi cấp CCCD")
    if (!consents.data) return (error.value = "Vui lòng xác nhận đã đồng ý chia sẻ dữ liệu cá nhân tại dulieucanhan.mafc.vn")
    if (!consents.app) return (error.value = "Vui lòng xác nhận đã tải app My Finance, đăng ký và xác thực NFC thành công")
    if (!consents.call) return (error.value = "Vui lòng đồng ý nhận cuộc gọi tư vấn")
  } else {
    if (!form.customer_type) {
      error.value = "Chọn nhóm của bạn"
      return
    }
    if (!consent.value) {
      error.value = "Vui lòng đồng ý để chúng tôi liên hệ tư vấn"
      return
    }
  }
  sending.value = true
  try {
    await api(`/api/v1/intake/${click.value}`, {
      method: "POST",
      body: { ...form, id_number: digits(form.id_number), loan_amount: amount.value, loan_term: Number(digits(form.loan_term)) || 0, consent: true,
        consent_data_share: consents.data, consent_app_nfc: consents.app, consent_call: consents.call },
    })
    done.value = true
    window.scrollTo({ top: 0 })
  } catch (err) {
    error.value = errorMessage(err, "Chưa gửi được, vui lòng thử lại")
  } finally {
    sending.value = false
  }
}
</script>

<template>
  <div class="lp" :style="{ '--c': accent }">
    <header class="lp__top">
      <img v-if="logo" :src="logo" :alt="brand" class="lp__logo" />
      <b v-else class="lp__brand">{{ brand }}</b>
      <span v-if="partner" class="lp__who">Đăng ký tư vấn · <b>{{ partner }}</b></span>
    </header>

    <section v-if="missing" class="lp__msg">
      <h1>Link không còn hiệu lực</h1>
      <p>Vui lòng liên hệ người đã gửi link cho bạn.</p>
    </section>

    <section v-else-if="data && (done || data.sent)" class="lp__msg">
      <span class="lp__tick"><Check :size="46" :stroke-width="2.6" /></span>
      <h1>Đã nhận thông tin</h1>
      <p>Nhân viên tư vấn sẽ gọi cho bạn qua số đã đăng ký. Vui lòng để ý điện thoại.</p>
    </section>

    <main v-else-if="data" class="lp__main">
      <div class="lp__side">
        <img v-if="data.banner_url" :src="data.banner_url" :alt="data.campaign_name" class="lp__banner" />
        <ol class="lp__steps">
          <li v-for="(s, i) in steps" :key="s.t"><b>{{ i + 1 }}</b><strong>{{ s.t }}</strong><small>{{ s.d }}</small></li>
        </ol>
      </div>
      <form class="lp__form" novalidate @submit.prevent="submit">
        <div class="lp__head">
          <h1>Đăng ký tư vấn khoản vay</h1>
          <p>Nhân viên sẽ gọi lại cho bạn.</p>
        </div>
        <div class="lp__grid">
          <label class="lp__f"><span>Họ và tên</span><input v-model="form.full_name" autocomplete="name" placeholder="Như trên CCCD" maxlength="100" /></label>
          <label class="lp__f"><span>Số điện thoại</span><input v-model="form.phone" type="tel" inputmode="tel" autocomplete="tel" placeholder="10 số" maxlength="14" /></label>
          <label class="lp__f"><span>Ngày sinh<small v-if="mafc"> (đủ {{ minAge }} tuổi)</small></span><input v-model="form.dob" type="date" autocomplete="bday" :max="mafc ? latestDob : todayISO" /></label>
          <label class="lp__f"><span>Số CCCD</span><input v-model="form.id_number" inputmode="numeric" autocomplete="off" placeholder="12 số" maxlength="14" /></label>
          <template v-if="mafc">
            <label class="lp__f"><span>Ngày cấp CCCD</span><input v-model="form.id_issue_date" type="date" :max="todayISO" /></label>
            <label class="lp__f">
              <span>Nơi cấp</span>
              <select v-model="form.id_issue_place">
                <option value="" disabled>Chọn nơi cấp</option>
                <option v-for="p in data.issue_places ?? []" :key="p.value" :value="p.value">{{ p.label }}</option>
              </select>
            </label>
          </template>
        </div>
        <label v-if="mafc" class="lp__f"><span>Số tiền cần vay</span><span class="lp__suffix"><input v-model="form.loan_amount" inputmode="numeric" placeholder="0" @blur="formatAmount" /><em>đ</em></span></label>
        <template v-else>
        <fieldset class="lp__f lp__kinds">
          <legend>Bạn thuộc nhóm</legend>
          <div>
            <label v-for="k in kinds" :key="k.value" :class="{ on: form.customer_type === k.value }">
              <input v-model="form.customer_type" type="radio" name="customer_type" :value="k.value" />{{ k.label }}
            </label>
          </div>
        </fieldset>
        <label class="lp__f">
          <span>Tỉnh / thành phố</span>
          <select v-model="form.province">
            <option value="" disabled>Chọn tỉnh, thành</option>
            <option v-for="p in provinces.data.value?.data ?? []" :key="p.code" :value="p.name">{{ p.name }}</option>
          </select>
        </label>
        <div class="lp__two">
          <label class="lp__f"><span>Số tiền cần vay</span><span class="lp__suffix"><input v-model="form.loan_amount" inputmode="numeric" placeholder="0" @blur="formatAmount" /><em>đ</em></span></label>
          <label class="lp__f"><span>Thời hạn</span><span class="lp__suffix"><input v-model="form.loan_term" inputmode="numeric" placeholder="0" maxlength="3" /><em>tháng</em></span></label>
        </div>
        <label class="lp__consent"><input v-model="consent" type="checkbox" /><span>Tôi đồng ý để {{ brand }} dùng thông tin trên để liên hệ tư vấn khoản vay.</span></label>
        </template>
        <template v-if="mafc">
          <label class="lp__consent"><input v-model="consents.data" type="checkbox" /><span>Tôi đã đồng ý chia sẻ dữ liệu cá nhân tại <a :href="data.data_url" target="_blank" rel="noopener">dulieucanhan.mafc.vn</a>.</span></label>
          <label class="lp__consent"><input v-model="consents.app" type="checkbox" /><span>Tôi đã tải app <b>My Finance</b>, đăng ký tài khoản và xác thực NFC thành công.</span></label>
          <label class="lp__consent"><input v-model="consents.call" type="checkbox" /><span>Tôi đồng ý nhận cuộc gọi tư vấn.</span></label>
        </template>
        <p v-if="error" class="lp__error" role="alert">{{ error }}</p>
        <button type="submit" class="lp__send" :disabled="sending">Gửi đăng ký</button>
        <div class="lp__trust">
          <span><ShieldCheck :size="17" /> Thông tin được bảo mật</span>
          <span><BadgeCheck :size="17" /> Không thu phí đăng ký</span>
        </div>
      </form>
    </main>
  </div>
</template>

<style scoped>
.lp { --text: #17142e; --muted: #6b6880; --line: #e6e3ee; min-height: 100dvh; background: #f6f5fb; color: var(--text); font-family: "Be Vietnam Pro", system-ui, -apple-system, "Segoe UI", Roboto, sans-serif; padding-bottom: calc(32px + env(safe-area-inset-bottom)); -webkit-text-size-adjust: 100%; }
.lp h1 { color: var(--text) !important; }
.lp__top { display: flex; align-items: center; justify-content: space-between; gap: 12px; height: 54px; padding: 0 16px; background: #fff; border-bottom: 1px solid #eeebf5; }
.lp__logo { height: 28px; width: auto; }
.lp__brand { font-size: 17px; font-weight: 900; }
.lp__who { font-size: 12.5px; color: var(--muted); text-align: right; }
.lp__who b { color: var(--text); }
.lp__main { display: flex; flex-direction: column; }
.lp__banner { display: block; width: 100%; height: auto; }
.lp__steps { display: none; }
.lp__form { position: relative; margin: -18px 12px 0; padding: 18px; background: #fff; border-radius: 22px; box-shadow: 0 12px 30px rgba(40, 20, 90, .10); display: flex; flex-direction: column; gap: 14px; }
.lp__head h1 { margin: 0; font-size: 20px; font-weight: 900; letter-spacing: -.01em; }
.lp__head p { margin: 4px 0 0; font-size: 13.5px; color: var(--muted); }
.lp__grid { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.lp__f { display: flex; flex-direction: column; gap: 6px; margin: 0; padding: 0; border: 0; min-width: 0; }
.lp__f > span, .lp__f legend { font-size: 13px; font-weight: 700; padding: 0; }
.lp__f input, .lp__f select { width: 100%; height: 48px; padding: 0 14px; border-radius: 12px; border: 1.5px solid var(--line); background: #fff; color: var(--text); font: inherit; font-size: 16px; box-sizing: border-box; }
.lp__f input:focus, .lp__f select:focus { outline: none; border-color: var(--c); box-shadow: 0 0 0 3px color-mix(in srgb, var(--c) 15%, transparent); }
.lp__kinds legend { margin-bottom: 6px; }
.lp__kinds > div { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.lp__kinds label { position: relative; height: 46px; border-radius: 12px; border: 1.5px solid var(--line); display: grid; place-items: center; font-size: 13.5px; font-weight: 700; cursor: pointer; text-align: center; }
.lp__kinds label.on { border-color: var(--c); color: var(--c); background: color-mix(in srgb, var(--c) 9%, #fff); }
.lp__kinds input { position: absolute; opacity: 0; pointer-events: none; }
.lp__two { display: grid; grid-template-columns: 1.4fr 1fr; gap: 12px; }
.lp__suffix { position: relative; display: block; }
.lp__suffix input { padding-right: 58px; }
.lp__suffix em { position: absolute; right: 14px; top: 50%; transform: translateY(-50%); font-style: normal; font-size: 13.5px; font-weight: 700; color: var(--muted); }
.lp__consent { display: flex; gap: 10px; align-items: flex-start; font-size: 12.5px; color: var(--muted); line-height: 1.45; }
.lp__consent a { color: var(--c); font-weight: 700; }
.lp__f span small { font-weight: 500; color: var(--muted); }
.lp__consent input { width: 18px; height: 18px; margin: 1px 0 0; accent-color: var(--c); flex-shrink: 0; }
.lp__error { margin: 0; padding: 10px 14px; border-radius: 12px; background: #fde8ec; color: #d12f4d; font-size: 13.5px; font-weight: 600; }
.lp__send { height: 54px; border: 0; border-radius: 14px; background: var(--c); color: #fff; font: inherit; font-size: 16px; font-weight: 800; box-shadow: 0 10px 22px color-mix(in srgb, var(--c) 33%, transparent); cursor: pointer; }
.lp__send:disabled { opacity: .6; }
.lp__trust { display: flex; gap: 18px; flex-wrap: wrap; }
.lp__trust span { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: var(--muted); }
.lp__trust svg { color: var(--c); }
.lp__msg { display: flex; flex-direction: column; align-items: center; gap: 12px; max-width: 520px; margin: 48px auto 0; padding: 0 24px; text-align: center; }
.lp__msg h1 { margin: 6px 0 0; font-size: 23px; font-weight: 900; }
.lp__msg p { margin: 0; font-size: 14.5px; color: var(--muted); line-height: 1.55; }
.lp__tick { width: 92px; height: 92px; border-radius: 50%; background: var(--c); color: #fff; display: grid; place-items: center; box-shadow: 0 14px 30px color-mix(in srgb, var(--c) 35%, transparent); }

@media (min-width: 900px) {
  .lp__top { height: 64px; padding: 0 40px; }
  .lp__logo { height: 34px; }
  .lp__who { font-size: 13px; }
  .lp__main { display: grid; grid-template-columns: minmax(0, 1.05fr) minmax(0, 1fr); gap: 40px; align-items: start; max-width: 1280px; margin: 0 auto; padding: 36px 56px; box-sizing: border-box; }
  .lp__side { display: flex; flex-direction: column; gap: 22px; }
  .lp__banner { border-radius: 20px; box-shadow: 0 16px 40px rgba(40, 20, 90, .14); }
  .lp__steps { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; margin: 0; padding: 0; list-style: none; }
  .lp__steps li { display: flex; flex-direction: column; gap: 6px; }
  .lp__steps b { width: 30px; height: 30px; border-radius: 50%; background: color-mix(in srgb, var(--c) 12%, #fff); color: var(--c); display: grid; place-items: center; font-size: 14px; }
  .lp__steps strong { font-size: 14px; }
  .lp__steps small { font-size: 12.5px; color: var(--muted); line-height: 1.4; }
  .lp__form { margin: 0; padding: 26px; border-radius: 22px; box-shadow: 0 16px 40px rgba(40, 20, 90, .10); position: sticky; top: 24px; }
  .lp__head h1 { font-size: 22px; }
  .lp__grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
