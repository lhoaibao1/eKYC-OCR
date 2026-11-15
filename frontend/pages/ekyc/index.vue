<script setup lang="ts">
import { BadgeCheck, CircleAlert, Clock, IdCard, LoaderCircle, LockKeyhole, ScanText, Smartphone } from "lucide-vue-next"
import { ApiError } from "~/lib/api/client"
import { closeSession, ekyc, openSession, type Challenge, type Me } from "~/lib/ekyc"
import { readCardQR, parseCardQR, type CardData } from "~/lib/cccd"
import { looksLikeCardText, readCard, warmUpOcr } from "~/lib/cardOcr"
import { shrinkImage } from "~/lib/image/shrink"
import type { FaceResult } from "~/components/ekyc/FaceChallenge.vue"

// The eKYC site: opened from the app with a one-time link. Card front → back → check the details read from the
// card → face check with a random challenge → send. The app then continues with the bank account step.
definePageMeta({ layout: "ekyc" })
type Step = "start" | "phone" | "front" | "back" | "info" | "face" | "sending" | "done" | "blocked"
const token = ref("")
const me = ref<Me | null>(null)
const step = ref<Step>("start")
const fatal = ref("")
const missing = ref<"" | "none" | "used" | "ended">("")
const loading = ref(true)

onMounted(async () => {
  const opened = await openSession()
  if ("missing" in opened) {
    missing.value = opened.missing // no valid link: nothing to show, and no way into the app from here
    loading.value = false
    return
  }
  token.value = opened.session
  try {
    me.value = (await ekyc<{ data: Me }>("me", token.value)).data
    if (me.value.status === "approved") step.value = "blocked"
  } catch {
    closeSession()
    missing.value = "ended"
  } finally {
    loading.value = false
  }
})

const steps: { key: Step; label: string }[] = [
  { key: "front", label: "Mặt trước" },
  { key: "back", label: "Mặt sau" },
  { key: "info", label: "Thông tin" },
  { key: "face", label: "Khuôn mặt" },
]
const at = computed(() => steps.findIndex((s) => s.key === step.value))

// Card
const front = ref<File | null>(null)
const back = ref<File | null>(null)
const form = reactive<CardData>({ id_number: "", old_id_number: "", full_name: "", date_of_birth: "", gender: "", address: "", issue_date: "" })
const qr = ref("")
const reading = ref("")
// Nghị định 356 (owner, 2026-11-15): card images and face photos are sensitive data — an unticked box, sent with the
// photos and recorded by the server (backend/server/consent.go).
const agreed = ref(false)
const privacyURL = computed(() => { try { return new URL(me.value?.return_url || "").origin + "/privacy" } catch { return "/privacy" } })
function begin() {
  warmUpOcr()
  step.value = "front"
}
function gotFront(f: File) {
  front.value = f
  step.value = "back"
}
// Address in today's form (province, ward, street) and the issuing authority.
type Place = { code: number; name: string }
const provinces = ref<Place[]>([])
const wards = ref<Place[]>([])
const issuers = ref<string[]>([])
const place = reactive({ province: 0, ward: 0, street: "", issuer: "", issuerTouched: false, oldAddress: "", split: false })
const getJSON = async <T,>(path: string) => ((await (await fetch(path)).json()) as { data: T }).data
onMounted(async () => {
  provinces.value = await getJSON<Place[]>("/api/v1/ekyc/ref/provinces").catch(() => [])
  issuers.value = await getJSON<string[]>("/api/v1/ekyc/ref/id-issuers").catch(() => [])
})
let placing = false // filling from the card: keep the ward that comes with the province
watch(() => place.province, async (code, old) => {
  if (placing) return
  wards.value = code ? await getJSON<Place[]>(`/api/v1/ekyc/ref/provinces/${code}/wards`).catch(() => []) : []
  if (old && code !== old) place.ward = 0
})
// Chip ID cards issued before 1 Jul 2024 name the police department; from then on, the Ministry of Public Security.
watch(() => form.issue_date, (d) => {
  if (place.issuerTouched || !d) return
  place.issuer = d >= "2024-07-01" ? "Bộ Công an" : "Cục Cảnh sát quản lý hành chính về trật tự xã hội"
})
async function placeAddress(raw: string) {
  if (!raw) return
  const res = await fetch(`/api/v1/ekyc/ref/address?q=${encodeURIComponent(raw)}`)
  if (!res.ok) {
    place.street = raw
    return
  }
  const a = (await res.json()).data as { province_code: number; ward_code: number; street: string; converted: boolean; split: boolean }
  placing = true
  place.province = a.province_code
  wards.value = await getJSON<Place[]>(`/api/v1/ekyc/ref/provinces/${a.province_code}/wards`).catch(() => [])
  place.ward = a.ward_code
  await nextTick()
  placing = false
  place.street = a.street
  place.oldAddress = a.converted ? raw : ""
  place.split = a.split
}
const composedAddress = computed(() => {
  const p = provinces.value.find((x) => x.code === place.province)?.name ?? ""
  const w = wards.value.find((x) => x.code === place.ward)?.name ?? ""
  return [place.street.trim(), w, p].filter(Boolean).join(", ")
})

async function gotBack(f: File) {
  back.value = f
  step.value = "info"
  reading.value = "Đang tìm mã QR…"
  try {
    const text = (await readCardQR(front.value!).catch(() => "")) || (await readCardQR(f).catch(() => ""))
    const found = text ? parseCardQR(text) : null
    if (found) {
      qr.value = text
      Object.assign(form, found)
    } else {
      const read = await readCard(front.value!, f, (s) => (reading.value = s))
      for (const [k, v] of Object.entries(read)) if (v) (form as Record<string, string>)[k] = v
    }
  } catch {
    // the fields stay open for typing
  } finally {
    await placeAddress(form.address).catch(() => {})
    reading.value = ""
  }
}
const badName = computed(() => looksLikeCardText(form.full_name))
const formOK = computed(() => /^\d{12}$/.test(form.id_number) && form.full_name.trim().split(/\s+/).length >= 2 && !badName.value && Boolean(form.date_of_birth) && Boolean(form.issue_date) && Boolean(place.issuer) && Boolean(place.province && place.ward && place.street.trim()))

// Face + send
const fetchChallenge = async () => (await ekyc<{ data: Challenge }>("challenge", token.value, { method: "POST" })).data
const sendError = ref("")
async function gotFace(face: FaceResult) {
  step.value = "sending"
  sendError.value = ""
  try {
    const body = new FormData()
    const q = qr.value ? parseCardQR(qr.value) : null
    const same = q && (Object.keys(q) as (keyof CardData)[]).every((k) => q[k] === form[k])
    body.append("qr", same ? qr.value : "")
    for (const [k, v] of Object.entries(form)) body.append(k, k === "address" ? composedAddress.value : v)
    body.append("id_issue_place", place.issuer)
    body.append("front", await shrinkImage(front.value!, 2000, 0.9))
    body.append("back", await shrinkImage(back.value!, 2000, 0.9))
    body.append("portrait", face.portrait, "portrait.jpg")
    face.steps.forEach((b, i) => b && body.append(`step_${i}`, b, `step_${i}.jpg`))
    body.append("challenge_id", face.challengeId)
    body.append("timings", JSON.stringify(face.timings))
    if (agreed.value) body.append("consent", "1")
    await ekyc("submit", token.value, { method: "POST", form: body })
    closeSession()
    step.value = "done"
  } catch (err) {
    sendError.value = (err as Error).message.includes("expired") ? "Phiên xác thực khuôn mặt đã hết hạn, làm lại bước khuôn mặt." : `Không gửi được: ${(err as Error).message}`
    step.value = "face"
  }
}
const vn = (iso: string) => (iso ? iso.split("-").reverse().join("/") : "")

// On a computer: a QR code with a fresh one-time link, to do it on the phone. This page then stops and waits: it
// says to carry on on the phone, follows what the phone is doing, and moves to "done" when the phone has sent
// it. "Cancel" kills the link (and a phone session already open) and goes back to the start, here.
const desktop = ref(false)
onMounted(() => (desktop.value = !window.matchMedia("(pointer: coarse)").matches))
const phoneQR = ref("")
const phoneActive = ref(false)
const phoneStep = ref("")
const phoneBusy = ref(false)
// Waiting for the phone: ask "where is the phone?" one request at a time (never a new one before the last answered),
// slower when the tab is hidden or the server struggles, and stop for good when the session is gone or after 35 min.
let polling = 0 // id of the running loop; a new id (or 0) stops the old one
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))
async function pollPhone(id: number) {
  const until = Date.now() + 35 * 60_000
  let failures = 0
  while (polling === id && step.value === "phone" && Date.now() < until) {
    await sleep(document.hidden ? 5000 : Math.min(2500 * 2 ** failures, 20_000))
    if (polling !== id) return
    try {
      const now = await ekyc<{ data: Me & { phone_active: boolean; phone_step: string } }>("me", token.value)
      failures = 0
      phoneActive.value = now.data.phone_active
      phoneStep.value = now.data.phone_step
      if (now.data.status === "pending") {
        polling = 0
        me.value = now.data
        closeSession()
        step.value = "done"
        return
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) { // this computer's own session has ended
        polling = 0
        closeSession()
        step.value = "start"
        missing.value = "ended"
        return
      }
      failures = Math.min(failures + 1, 3)
    }
  }
  if (polling === id && step.value === "phone") { // 35 minutes: the QR code is long dead
    polling = 0
    step.value = "start"
  }
}
async function toPhone() {
  phoneBusy.value = true
  try {
    const res = await ekyc<{ data: { url: string } }>("phone-link", token.value, { method: "POST" })
    phoneQR.value = res.data.url
    phoneActive.value = false
    phoneStep.value = ""
    step.value = "phone"
    polling = Date.now()
    void pollPhone(polling)
  } catch {
    phoneQR.value = ""
  } finally {
    phoneBusy.value = false
  }
}
async function cancelPhone() {
  phoneBusy.value = true
  polling = 0
  await ekyc("phone-link/cancel", token.value, { method: "POST" }).catch(() => {})
  phoneQR.value = ""
  phoneActive.value = false
  phoneStep.value = ""
  phoneBusy.value = false
  step.value = "start"
}
onBeforeUnmount(() => (polling = 0))

// Tell the server which step this page is on: a computer waiting for this phone shows it.
watch(step, (now) => {
  if (!token.value || !["start", "front", "back", "info", "face", "sending"].includes(now)) return
  const form = new FormData()
  form.append("step", now)
  ekyc("progress", token.value, { method: "POST", form }).catch(() => {})
})
watch(token, (t) => {
  if (!t) return
  const form = new FormData()
  form.append("step", step.value)
  if (["start", "front", "back", "info", "face", "sending"].includes(step.value)) ekyc("progress", t, { method: "POST", form }).catch(() => {})
})
</script>
<template>
  <div class="ep">
    <p v-if="loading" class="ep-center"><LoaderCircle :size="22" class="ep-spin" /></p>
    <div v-else-if="missing" class="ep-gone">
      <div class="ep-gone-bot">
        <span class="ep-gone-ring" /><span class="ep-gone-ring ep-gone-ring--2" />
        <Mascot mood="error" :size="200" />
      </div>
      <p class="ep-gone-code">404</p>
      <h1>Link không tồn tại</h1>
      <p>{{ missing === "used" ? "Link này đã được dùng hoặc đã hết hạn. Mỗi link chỉ mở được một lần." : missing === "ended" ? "Phiên xác minh đã kết thúc." : "Liên kết bạn truy cập không tồn tại hoặc đã hết hạn." }}</p>
    </div>
    <div v-else-if="fatal" class="ek-card ep-center-card">
      <CircleAlert :size="40" class="ep-amber" />
      <h1>Không mở được eKYC</h1>
      <p>{{ fatal }}</p>
    </div>
    <template v-else-if="me">
      <ol v-if="at >= 0" class="ep-progress">
        <li v-for="(s, i) in steps" :key="s.key" :class="{ 'ep-on': i === at, 'ep-past': i < at }"><span>{{ i + 1 }}</span>{{ s.label }}</li>
      </ol>

      <div v-if="step === 'start'" class="ek-card">
        <div class="ep-hero"><IdCard :size="44" /></div>
        <h1>Xin chào {{ me.name || me.email }}</h1>
        <p v-if="me.status === 'requested'" class="ep-note">Quản trị viên yêu cầu bạn định danh lại{{ me.note ? `: ${me.note}` : "" }}.</p>
        <p v-else-if="me.status === 'rejected'" class="ep-note">Hồ sơ trước chưa được duyệt{{ me.note ? `: ${me.note}` : "" }}. Hãy làm lại.</p>
        <p v-else-if="me.status === 'pending'" class="ep-note ep-note--info">Bạn đã gửi định danh và đang chờ duyệt. Làm lại sẽ thay hồ sơ cũ.</p>
        <p>Chuẩn bị <b>CCCD gắn chip bản gốc</b>. Mất khoảng 2 phút:</p>
        <ol class="ep-list">
          <li><i>1</i><span><b>Chụp hoặc tải ảnh</b> 2 mặt CCCD</span></li>
          <li><i>2</i><span><b>Kiểm tra</b> thông tin hệ thống đọc từ thẻ</span></li>
          <li><i>3</i><span><b>Xác thực khuôn mặt</b> theo yêu cầu ngẫu nhiên</span></li>
        </ol>
        <label v-if="me.consent_needed" class="ep-consent">
          <input v-model="agreed" type="checkbox" />
          <span>Tôi đồng ý để {{ me.brand || "chúng tôi" }} xử lý <b>ảnh hai mặt CCCD, thông tin trên thẻ, ảnh chân dung và dữ liệu sinh trắc học khuôn mặt</b> — là <b>dữ liệu cá nhân nhạy cảm</b> — để xác thực danh tính người làm tiếp thị liên kết, theo <a :href="privacyURL" target="_blank" rel="noopener">Chính sách bảo vệ dữ liệu cá nhân</a>. Tôi có thể rút lại sự đồng ý bất cứ lúc nào.</span>
        </label>
        <button type="button" class="ek-btn" :disabled="me.consent_needed && !agreed" @click="begin">Bắt đầu</button>
        <button v-if="desktop" type="button" class="ek-btn ek-btn--ghost" :disabled="phoneBusy || (me.consent_needed && !agreed)" @click="toPhone">
          <Smartphone :size="18" /> Làm trên điện thoại (quét QR)
        </button>
        <p class="ep-muted"><LockKeyhole :size="13" /> Ảnh được mã hóa khi lưu, chỉ bộ phận duyệt hồ sơ xem được.</p>
      </div>

      <PhoneLink v-else-if="step === 'phone'" :url="phoneQR" :active="phoneActive" :step="phoneStep" :busy="phoneBusy" @cancel="cancelPhone" @retry="toPhone" />

      <div v-else-if="step === 'front'" class="ek-card">
        <h1>Mặt trước CCCD</h1>
        <p class="ep-muted">Mặt có ảnh chân dung và số CCCD.</p>
        <CardCapture side="front" @done="gotFront" />
      </div>

      <div v-else-if="step === 'back'" class="ek-card">
        <h1>Mặt sau CCCD</h1>
        <p class="ep-muted">Mặt có dải ký tự ở dưới cùng.</p>
        <CardCapture side="back" @done="gotBack" />
        <button type="button" class="ek-btn ek-btn--ghost" @click="step = 'front'">Chụp lại mặt trước</button>
      </div>

      <div v-else-if="step === 'info'" class="ek-card">
        <h1>Thông tin trên thẻ</h1>
        <div v-if="reading" class="ep-reading">
          <LoaderCircle :size="26" class="ep-spin" />
          <b>{{ reading }}</b>
          <span>Lần đầu cần tải bộ đọc chữ (khoảng 12 MB), vui lòng chờ và giữ nguyên trang.</span>
        </div>
        <template v-else>
          <p class="ep-status" :class="formOK ? 'ep-ok' : 'ep-bad'"><ScanText :size="17" /> {{ formOK ? "Kiểm tra lại, sửa nếu có chỗ sai với thẻ." : "Chưa đọc đủ — hãy điền đúng như trên thẻ." }}</p>
          <label class="ek-field"><span>Số CCCD</span><input v-model="form.id_number" inputmode="numeric" maxlength="12" /></label>
          <label class="ek-field"><span>Họ và tên</span><input v-model="form.full_name" autocapitalize="characters" /></label>
          <p v-if="badName" class="ep-bad ep-namewarn">Đây là chữ in trên thẻ, không phải họ tên. Gõ lại đúng họ tên của bạn.</p>
          <div class="ep-two">
            <label class="ek-field"><span>Ngày sinh</span><input v-model="form.date_of_birth" type="date" /></label>
            <label class="ek-field"><span>Giới tính</span><select v-model="form.gender"><option value="">—</option><option>Nam</option><option>Nữ</option></select></label>
          </div>
          <label class="ek-field"><span>Ngày cấp</span><input v-model="form.issue_date" type="date" /></label>
          <label class="ek-field"><span>Nơi cấp</span>
            <select v-model="place.issuer" @change="place.issuerTouched = true"><option value="">— Chọn —</option><option v-for="x in issuers" :key="x" :value="x">{{ x }}</option></select>
          </label>
          <div class="ep-addr">
            <span class="ep-addr-title">Nơi thường trú (địa chỉ mới)</span>
            <p v-if="place.oldAddress" class="ep-addr-note">Đã chuyển từ địa chỉ cũ trên thẻ: <i>{{ place.oldAddress }}</i><template v-if="place.split"> — phường/xã cũ đã tách, hãy kiểm tra lại.</template></p>
            <label class="ek-field"><span>Tỉnh / Thành phố</span>
              <select v-model.number="place.province"><option :value="0">— Chọn —</option><option v-for="p in provinces" :key="p.code" :value="p.code">{{ p.name }}</option></select>
            </label>
            <label class="ek-field"><span>Phường / Xã</span>
              <select v-model.number="place.ward" :disabled="!place.province"><option :value="0">{{ place.province ? "— Chọn —" : "Chọn tỉnh trước" }}</option><option v-for="w in wards" :key="w.code" :value="w.code">{{ w.name }}</option></select>
            </label>
            <label class="ek-field"><span>Số nhà, đường, thôn/ấp</span><input v-model="place.street" /></label>
          </div>
          <div class="ek-sticky">
            <button type="button" class="ek-btn" :disabled="!formOK" @click="step = 'face'">Thông tin đúng, tiếp tục</button>
            <button type="button" class="ek-btn ek-btn--ghost" @click="step = 'front'">Chụp lại thẻ</button>
          </div>
        </template>
      </div>

      <div v-else-if="step === 'face'" class="ek-card">
        <p v-if="sendError" class="ep-note">{{ sendError }}</p>
        <FaceChallenge :fetch-challenge="fetchChallenge" @done="gotFace" />
      </div>

      <div v-else-if="step === 'sending'" class="ek-card ep-center-card">
        <LoaderCircle :size="40" class="ep-spin" />
        <h1>Đang gửi hồ sơ…</h1>
      </div>

      <div v-else-if="step === 'done'" class="ek-card ep-center-card">
        <Clock :size="44" class="ep-amber" />
        <h1>Đã gửi định danh</h1>
        <p v-if="form.full_name">Hồ sơ của <b>{{ form.full_name }}</b> ({{ form.id_number }}, sinh {{ vn(form.date_of_birth) }}) đang <b>chờ phê duyệt định danh</b>. Bạn quay lại hệ thống và dùng bình thường trong lúc chờ.</p>
        <p v-else>Hồ sơ đã gửi và đang <b>chờ phê duyệt định danh</b>. Bạn quay lại hệ thống và dùng bình thường trong lúc chờ.</p>
        <a class="ek-btn" :href="me.return_url">Quay lại {{ me.brand || "hệ thống" }}</a>
      </div>

      <div v-else-if="step === 'blocked'" class="ek-card ep-center-card">
        <BadgeCheck :size="44" class="ep-green" />
        <h1>Tài khoản đã được phê duyệt</h1>
        <p>Định danh của bạn đã được duyệt, không cần làm lại.</p>
        <a class="ek-btn" :href="me.return_url">Quay lại {{ me.brand || "hệ thống" }}</a>
      </div>
    </template>
  </div>
</template>
<style scoped>
.ep { display: grid; gap: 16px; }
.ep h1 { margin: 0; font-size: 1.35rem; font-weight: 800; color: #fff; }
.ep p { margin: 0; line-height: 1.5; color: rgba(255, 255, 255, .82); }
.ep-center { display: grid; place-items: center; min-height: 40vh; }
.ep-center-card { justify-items: center; text-align: center; padding: 28px 20px; }
.ep-spin { animation: ep-spin 1s linear infinite; }
@keyframes ep-spin { to { transform: rotate(360deg); } }
.ep-amber { color: #fbbf24; }
.ep-green { color: #4ade80; }
.ep-hero { display: grid; place-items: center; width: 76px; height: 76px; border-radius: 22px; background: rgba(96, 165, 250, .15); color: #93c5fd; }
.ep-list { margin: 0; padding: 0; list-style: none; display: grid; gap: 10px; color: rgba(255, 255, 255, .88); }
.ep-list li { display: flex; align-items: flex-start; gap: 12px; line-height: 1.45; }
.ep-list i { flex: none; display: grid; place-items: center; width: 26px; height: 26px; border-radius: 50%; background: rgba(96, 165, 250, .2); color: #93c5fd; font-style: normal; font-size: .8rem; font-weight: 700; }
.ep-muted { display: flex; align-items: center; gap: 6px; font-size: .82rem; color: rgba(255, 255, 255, .55) !important; }
.ep-note { padding: 10px 12px; border-radius: 12px; background: rgba(251, 191, 36, .14); color: #fde68a !important; font-size: .9rem; }
.ep-note--info { background: rgba(96, 165, 250, .14); color: #bfdbfe !important; }
.ep-progress { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 6px; margin: 0; padding: 0; list-style: none; }
.ep-progress li { display: grid; justify-items: center; gap: 4px; font-size: .72rem; color: rgba(255, 255, 255, .45); text-align: center; }
.ep-progress span { display: grid; place-items: center; width: 26px; height: 26px; border-radius: 50%; background: rgba(255, 255, 255, .12); font-weight: 700; }
.ep-progress .ep-on { color: #fff; }
.ep-progress .ep-on span { background: #3b82f6; }
.ep-progress .ep-past span { background: #22c55e; }
.ep-reading { display: grid; justify-items: center; gap: 10px; padding: 36px 8px; text-align: center; }
.ep-reading span { font-size: .84rem; color: rgba(255, 255, 255, .6); }
.ep-status { display: flex; align-items: center; gap: 8px; font-weight: 600; }
.ep-ok { color: #86efac !important; }
.ep-bad { color: #fde68a !important; }
.ep-two { display: grid; grid-template-columns: minmax(0, 1.3fr) minmax(0, 1fr); gap: 10px; }
@media (max-width: 440px) { .ep-two { grid-template-columns: minmax(0, 1fr); } }
.ep-addr { display: grid; grid-template-columns: minmax(0, 1fr); min-width: 0; gap: 12px; padding: 12px; border-radius: 14px; background: rgba(255, 255, 255, .04); border: 1px solid rgba(255, 255, 255, .08); }
.ep-addr-title { font-size: .85rem; font-weight: 700; color: #fff; }
.ep-addr-note { font-size: .82rem; color: #bfdbfe !important; overflow-wrap: anywhere; }


.ep-gone { display: grid; justify-items: center; gap: 10px; padding: 6vh 0 0; text-align: center; animation: ep-rise .7s cubic-bezier(.2, .9, .3, 1.2) both; }
.ep-gone-bot { position: relative; display: grid; place-items: center; width: 240px; height: 240px; }
.ep-gone-bot > :deep(.mascot) { position: relative; z-index: 1; animation: ep-float 3.2s ease-in-out infinite; }
.ep-gone-ring { position: absolute; inset: 20px; border-radius: 50%; border: 2px solid rgba(248, 113, 113, .45); animation: ep-pulse 2.6s ease-out infinite; }
.ep-gone-ring--2 { animation-delay: 1.3s; }
.ep-gone-code { margin: 0; font-size: 3.2rem; font-weight: 900; letter-spacing: .12em; line-height: 1; background: linear-gradient(135deg, #fca5a5, #f87171 45%, #fbbf24); -webkit-background-clip: text; background-clip: text; color: transparent !important; animation: ep-glitch 3.5s steps(1) infinite; }
.ep-gone h1 { font-size: 1.6rem; }
.ep-gone p:last-child { max-width: 22rem; color: rgba(255, 255, 255, .7); }
@keyframes ep-rise { from { opacity: 0; transform: translateY(24px) scale(.96); } to { opacity: 1; transform: none; } }
@keyframes ep-float { 0%, 100% { transform: translateY(0); } 50% { transform: translateY(-10px); } }
@keyframes ep-pulse { from { transform: scale(.7); opacity: .9; } to { transform: scale(1.25); opacity: 0; } }
@keyframes ep-glitch { 0%, 92%, 100% { transform: none; } 93% { transform: translate(-3px, 1px) skewX(-8deg); } 95% { transform: translate(3px, -1px) skewX(6deg); } 97% { transform: translate(-1px, 0); } }
@media (prefers-reduced-motion: reduce) { .ep-gone, .ep-gone-ring, .ep-gone-code, .ep-gone-bot > :deep(.mascot) { animation: none; } }
.ep-consent { display: flex; gap: 10px; align-items: flex-start; margin: 4px 0 14px; padding: 12px; border: 1px solid rgba(127, 140, 170, .35); border-radius: 12px; font-size: 13px; line-height: 1.55; text-align: left; cursor: pointer; }
.ep-consent input { flex: none; width: 18px; height: 18px; margin-top: 2px; accent-color: currentColor; }
.ep-consent a { text-decoration: underline; }
</style>
