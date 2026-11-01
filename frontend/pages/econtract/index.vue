<script setup lang="ts">
import { CheckCircle2, Download, FileX, Mail, PenLine } from "lucide-vue-next"
import { closeSession, econtract, openSession } from "~/lib/econtract"
import { downloadFile } from "~/lib/download"
import { formatStamp } from "~/lib/format/date"

// The contract site (owner, 2026-10-11: "khi ký sẽ chuyển qua web econtract.3rdvn.io.vn giống như ekyc"): opened
// from the app with a one-time link; the member reads the agreement page by page, finds "KÝ TẠI ĐÂY", and signs with
// their own name and a code mailed to them. No link, a used link, or a closed session: the 404 page, nothing else.
definePageMeta({ layout: "econtract" })
type PartyB = { name: string }
type Me = { id: string; version: number; number: string; status: string; party_b: PartyB; missing?: string[]; email?: string; app_url: string; brand?: string; signed_at?: string; signed_email?: string; ip?: string; device?: string; digest?: string; close_reason?: string }
const token = ref("")
const missing = ref<"" | "none" | "used" | "ended">("")
const me = ref<Me | null>(null)
const fatal = ref("")
const viewer = ref<{ toSign: () => void } | null>(null)
onMounted(async () => {
  const opened = await openSession()
  if ("missing" in opened) {
    missing.value = opened.missing
    return
  }
  token.value = opened.session
  await load()
})
async function load() {
  try {
    me.value = (await econtract<{ data: Me }>("me", token.value)).data
  } catch (err) {
    if ((err as { status?: number }).status === 401) {
      closeSession()
      missing.value = "ended"
    } else fatal.value = err instanceof Error ? err.message : "Không mở được hợp đồng"
  }
}
const headers = computed(() => ({ "X-Contract-Token": token.value }))
const waiting = computed(() => me.value?.status === "requested")
const signed = computed(() => me.value?.status === "signed" || me.value?.status === "approved")

// Signing.
const sheet = ref(false)
const code = ref("")
const agree = ref(false)
const sentTo = ref("")
const wait = ref(0)
const busy = ref(false)
const error = ref("")
let timer: ReturnType<typeof setInterval> | undefined
function countdown(n: number) {
  wait.value = n
  clearInterval(timer)
  timer = setInterval(() => { wait.value = Math.max(0, wait.value - 1); if (!wait.value) clearInterval(timer) }, 1000)
}
onBeforeUnmount(() => clearInterval(timer))
async function sendCode() {
  error.value = ""
  try {
    const res = await econtract<{ data: { email: string; wait: number } }>("otp", token.value, { method: "POST", body: {} })
    sentTo.value = res.data.email
    countdown(res.data.wait)
    return true
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Không gửi được mã"
    return (err as { status?: number }).status === 429 // a code was sent a moment ago: carry on with it
  }
}
async function startSign() {
  code.value = ""
  agree.value = false
  sheet.value = true
  if (!wait.value) await sendCode()
}
async function sign() {
  error.value = ""
  if (!/^\d{6}$/.test(code.value)) return (error.value = "Nhập đủ 6 số trong email")
  if (!agree.value) return (error.value = "Tích đồng ý với nội dung hợp đồng")
  busy.value = true
  try {
    me.value = { ...(me.value as Me), ...(await econtract<{ data: Me }>("sign", token.value, { method: "POST", body: { code: code.value, agree: true } })).data }
    sheet.value = false
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Không ký được"
  } finally {
    busy.value = false
  }
}
async function download() {
  try {
    await downloadFile("/api/v1/econtract/file", "hop-dong.docx", headers.value)
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Không tải được"
  }
}
const proof = computed<[string, string][]>(() => {
  const x = me.value
  if (!x?.signed_at) return []
  return [["Số hợp đồng", x.version > 1 ? `${x.number} · lần ${x.version}` : x.number], ["Bên B", x.party_b.name.toUpperCase()], ["Ký lúc", formatStamp(x.signed_at)], ["Xác thực", `OTP email ${x.signed_email ?? ""}`], ["IP", x.ip ?? ""], ["Thiết bị", x.device ?? ""], ["Mã toàn vẹn", x.digest ? `${x.digest.slice(0, 6)}…${x.digest.slice(-6)}` : ""]]
})
</script>
<template>
  <div class="es">
    <div v-if="missing" class="es-gone">
      <Mascot mood="error" :size="180" />
      <p class="es-gone-code">404</p>
      <h1>Link không tồn tại</h1>
      <p>{{ missing === "used" ? "Link này đã được dùng hoặc đã hết hạn. Mỗi link chỉ mở được một lần." : missing === "ended" ? "Phiên ký đã kết thúc." : "Liên kết bạn truy cập không tồn tại hoặc đã hết hạn." }}</p>
    </div>
    <div v-else-if="fatal" class="es-card es-center"><h1>Không mở được hợp đồng</h1><p>{{ fatal }}</p></div>
    <template v-else-if="me">
      <section v-if="signed" class="es-done">
        <span class="es-done-icon"><CheckCircle2 :size="44" /></span>
        <h1>Đã ký hợp đồng</h1>
        <p>Công ty sẽ ký số để duyệt; bạn nhận thông báo khi hợp đồng được duyệt.</p>
        <dl class="es-rows"><div v-for="[k, v] in proof" :key="k"><dt>{{ k }}</dt><dd>{{ v }}</dd></div></dl>
        <button type="button" class="es-btn" @click="download"><Download :size="18" /> Tải hợp đồng (.docx)</button>
        <a :href="me.app_url" class="es-btn es-btn--ghost">Quay lại {{ me.brand || "3RDHub" }}</a>
      </section>
      <section v-else-if="!waiting" class="es-card es-center">
        <FileX :size="40" />
        <h1>Hợp đồng này không còn chờ ký</h1>
        <p>{{ me.close_reason || "Yêu cầu ký đã được hủy." }}</p>
        <a :href="me.app_url" class="es-btn es-btn--ghost">Quay lại {{ me.brand || "3RDHub" }}</a>
      </section>
      <template v-else>
        <div class="es-head es-card">
          <div><small>Hợp đồng dịch vụ số</small><b>{{ me.number }}<span v-if="me.version > 1"> · lần {{ me.version }}</span></b></div>
          <span class="es-pill">Chờ bạn ký</span>
        </div>
        <p v-if="me.missing?.length" class="es-alert">Hồ sơ còn thiếu <b>{{ me.missing.join(", ") }}</b>. Quay lại {{ me.brand || "3RDHub" }} bổ sung rồi mở lại trang ký.</p>
        <ContractViewer ref="viewer" src="/api/v1/econtract/file?view=1" :headers="headers" :version="me.id" @sign="startSign" />
        <div class="es-bar">
          <button type="button" class="es-btn" :disabled="!!me.missing?.length" @click="startSign"><PenLine :size="18" /> Ký hợp đồng</button>
          <button type="button" class="es-btn es-btn--ghost es-btn--auto" @click="viewer?.toSign()">Chỗ ký</button>
        </div>
      </template>
    </template>

    <div v-if="sheet" class="es-sheet" role="dialog" aria-modal="true" aria-label="Ký hợp đồng" @click.self="sheet = false">
      <form class="es-sheet-box" @submit.prevent="sign">
        <span class="es-grip" />
        <h2>Ký hợp đồng</h2>
        <div class="es-stamp">
          <small>ĐẠI DIỆN BÊN B / FOR PARTY B</small>
          <span class="es-script">{{ me?.party_b.name }}</span>
          <b>{{ me?.party_b.name.toUpperCase() }}</b>
          <em>Chữ ký điện tử · tự lấy từ họ tên của bạn</em>
        </div>
        <p class="es-mail"><Mail :size="18" /> <span>Mã 6 số {{ sentTo ? "đã gửi tới" : "sẽ gửi tới" }} <b>{{ sentTo || me?.email }}</b>, dùng trong 10 phút.</span></p>
        <input v-model="code" class="es-code" inputmode="numeric" autocomplete="one-time-code" maxlength="6" placeholder="••••••" aria-label="Mã OTP" />
        <label class="es-agree"><input v-model="agree" type="checkbox" /> <span>Tôi đã đọc, hiểu và đồng ý toàn bộ Hợp đồng số {{ me?.number }} và Phụ lục 1.</span></label>
        <p v-if="error" class="es-err">{{ error }}</p>
        <button type="submit" class="es-btn" :disabled="busy">Xác nhận ký</button>
        <button type="button" class="es-resend" :disabled="wait > 0" @click="sendCode">Chưa nhận được mã? <b>{{ wait > 0 ? `Gửi lại (${wait}s)` : "Gửi lại" }}</b></button>
      </form>
    </div>
  </div>
</template>
<style scoped>
.es { display: grid; gap: 14px; padding-bottom: 96px; }
.es-card { padding: 16px; border-radius: 20px; background: #fff; box-shadow: 0 1px 2px rgba(22,19,43,.04), 0 8px 24px rgba(22,19,43,.06); }
.es-center { display: grid; justify-items: center; gap: 10px; text-align: center; padding: 32px 18px; color: #6b6880; }
.es-center h1 { margin: 0; font-size: 1.2rem; color: #16132b; }
.es-center p { margin: 0; }
.es-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
.es-head small { display: block; font-size: .75rem; color: #6b6880; }
.es-head b { font-size: 1.05rem; }
.es-head b span { color: #6d4aff; }
.es-pill { padding: 5px 11px; border-radius: 999px; background: #fff4df; color: #b26a00; font-size: .75rem; font-weight: 700; white-space: nowrap; }
.es-alert { margin: 0; padding: 12px 14px; border-radius: 16px; background: #fdecef; color: #c23b4e; font-size: .85rem; line-height: 1.45; }
.es-bar { position: fixed; z-index: 30; left: 0; right: 0; bottom: 0; display: grid; grid-template-columns: 1fr auto; gap: 10px; padding: 12px max(16px, env(safe-area-inset-right)) max(16px, env(safe-area-inset-bottom)) max(16px, env(safe-area-inset-left)); background: #fff; box-shadow: 0 -8px 24px rgba(22,19,43,.1); }
@media (min-width: 900px) { .es-bar { left: 50%; right: auto; transform: translateX(-50%); width: 560px; bottom: 16px; border-radius: 20px; } }
.es-btn { display: inline-flex; align-items: center; justify-content: center; gap: 8px; min-height: 52px; padding: 0 20px; border: 0; border-radius: 16px; background: #6d4aff; color: #fff; font: inherit; font-weight: 800; font-size: 1rem; text-decoration: none; cursor: pointer; }
.es-btn:disabled { opacity: .45; cursor: default; }
.es-btn--ghost { background: #fff; color: #6d4aff; border: 1.5px solid #e4def9; }
.es-btn--auto { padding: 0 18px; }
.es-done { display: grid; gap: 12px; max-width: 480px; margin: 12px auto 0; text-align: center; }
.es-done-icon { justify-self: center; width: 84px; height: 84px; border-radius: 50%; display: grid; place-items: center; background: #e6f6ef; color: #0f8a5f; }
.es-done h1 { margin: 4px 0 0; font-size: 1.4rem; }
.es-done > p { margin: 0; color: #6b6880; font-size: .9rem; }
.es-rows { margin: 0; padding: 6px 16px; border-radius: 18px; background: #fff; text-align: left; box-shadow: 0 1px 2px rgba(22,19,43,.04), 0 8px 24px rgba(22,19,43,.06); }
.es-rows div { display: flex; justify-content: space-between; gap: 12px; padding: 10px 0; border-top: 1px solid #eeebf5; }
.es-rows div:first-child { border-top: 0; }
.es-rows dt { color: #6b6880; font-size: .82rem; }
.es-rows dd { margin: 0; font-weight: 700; font-size: .85rem; text-align: right; word-break: break-word; }
.es-sheet { position: fixed; inset: 0; z-index: 50; display: grid; align-items: end; justify-items: center; background: rgba(22,19,43,.45); }
.es-sheet-box { width: 100%; max-width: 520px; display: grid; gap: 12px; padding: 10px 18px max(22px, env(safe-area-inset-bottom)); border-radius: 26px 26px 0 0; background: #fff; }
@media (min-width: 600px) { .es-sheet { align-items: center; } .es-sheet-box { border-radius: 26px; } }
.es-grip { justify-self: center; width: 44px; height: 5px; border-radius: 3px; background: #eeebf5; }
.es-sheet-box h2 { margin: 0; font-size: 1.15rem; }
.es-stamp { display: grid; justify-items: center; gap: 2px; padding: 14px; border-radius: 18px; border: 1.5px dashed #8b6cff; background: #f6f3ff; text-align: center; }
.es-stamp small { font-size: .7rem; font-weight: 700; letter-spacing: .04em; color: #6b6880; }
.es-stamp em { font-style: normal; font-size: .72rem; color: #6b6880; }
.es-script { font-family: "Segoe Script", "Brush Script MT", cursive; font-size: 1.7rem; color: #1e1452; }
.es-mail { display: flex; gap: 8px; margin: 0; font-size: .85rem; color: #6b6880; }
.es-mail :deep(svg) { flex-shrink: 0; color: #6d4aff; }
.es-code { height: 56px; border-radius: 14px; border: 1.5px solid #e4def9; text-align: center; font: inherit; font-size: 1.6rem; font-weight: 800; letter-spacing: .5em; outline: none; }
.es-code:focus { border-color: #6d4aff; }
.es-agree { display: flex; gap: 10px; align-items: flex-start; font-size: .85rem; line-height: 1.45; }
.es-agree input { width: 18px; height: 18px; margin-top: 1px; flex-shrink: 0; accent-color: #6d4aff; }
.es-err { margin: 0; color: #c23b4e; font-size: .85rem; }
.es-resend { border: 0; background: none; font: inherit; font-size: .85rem; color: #6b6880; cursor: pointer; }
.es-resend b { color: #6d4aff; }
.es-gone { display: grid; justify-items: center; gap: 8px; padding: 6vh 0 0; text-align: center; }
.es-gone-code { margin: 0; font-size: 3rem; font-weight: 900; letter-spacing: .12em; color: #c23b4e; }
.es-gone h1 { margin: 0; font-size: 1.5rem; }
.es-gone p:last-child { max-width: 22rem; color: #6b6880; }
</style>
