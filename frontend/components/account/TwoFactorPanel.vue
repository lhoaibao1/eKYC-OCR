<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

type State = { enabled: boolean; recovery_left: number }
const client = useQueryClient()
const key = ["/api/v1/tenant/account/2fa"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: State }>("/api/v1/tenant/account/2fa") })
const state = computed(() => query.data.value?.data)

// Turning it on: scan the code (or type the key), then prove it works with one code from the app.
// On a phone the QR cannot be scanned by the same phone: the otpauth link adds the account straight to the app.
const phone = usePhone()
const setup = ref<{ secret: string; uri: string; issuer?: string; account?: string } | null>(null)
const code = ref("")
const busy = ref(false)
const shown = ref<string[]>([]) // recovery codes, visible once
const password = ref("")
const proof = ref("")
const mode = ref<"" | "off" | "codes">("")

async function start() {
  busy.value = true
  try {
    setup.value = (await api<{ data: { secret: string; uri: string; issuer?: string; account?: string } }>("/api/v1/tenant/account/2fa/setup", { method: "POST", body: {} })).data
    code.value = ""
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không bắt đầu được") })
  } finally {
    busy.value = false
  }
}
async function enable() {
  busy.value = true
  try {
    const res = await api<{ data: { recovery_codes: string[] } }>("/api/v1/tenant/account/2fa/enable", { method: "POST", body: { code: code.value } })
    shown.value = res.data.recovery_codes
    setup.value = null
    await client.invalidateQueries({ queryKey: key })
    toast({ tone: "success", title: "Đã bật xác thực 2 lớp" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Mã không đúng") })
  } finally {
    busy.value = false
  }
}
async function confirmAction() {
  busy.value = true
  try {
    if (mode.value === "off") {
      await api("/api/v1/tenant/account/2fa/disable", { method: "POST", body: { password: password.value, code: proof.value } })
      toast({ tone: "success", title: "Đã tắt xác thực 2 lớp" })
    } else {
      const res = await api<{ data: { recovery_codes: string[] } }>("/api/v1/tenant/account/2fa/recovery", { method: "POST", body: { password: password.value, code: proof.value } })
      shown.value = res.data.recovery_codes
    }
    mode.value = ""
    password.value = ""
    proof.value = ""
    await client.invalidateQueries({ queryKey: key })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thực hiện được") })
  } finally {
    busy.value = false
  }
}
async function copyCodes() {
  try {
    await navigator.clipboard.writeText(shown.value.join("\n"))
    toast({ tone: "success", title: "Đã chép mã khôi phục" })
  } catch {
    toast({ tone: "error", title: "Không chép được, hãy tự ghi lại" })
  }
}
</script>
<template>
  <div class="grid gap-4">
    <section v-if="shown.length" class="nova-card sec">
      <h3>Lưu các mã khôi phục</h3>
      <p class="sec__hint">Mỗi mã dùng được <b>một lần</b> khi bạn mất điện thoại. Chúng chỉ hiện <b>lần này</b> — hãy chép hoặc chụp lại và cất nơi an toàn.</p>
      <ul class="sec__codes"><li v-for="c in shown" :key="c">{{ c }}</li></ul>
      <div class="sec__row">
        <button class="btn" type="button" @click="copyCodes">Chép tất cả</button>
        <button class="btn btn--primary" type="button" @click="shown = []">Tôi đã lưu</button>
      </div>
    </section>

    <section class="nova-card sec">
      <div class="sec__head">
        <div>
          <h3>Xác thực 2 lớp cho tài khoản của tôi</h3>
          <p class="sec__hint">
            <template v-if="state?.enabled">Đang <b>bật</b>. Còn {{ state.recovery_left }} mã khôi phục chưa dùng.</template>
            <template v-else>Đang <b>tắt</b>. Bật để tài khoản an toàn hơn kể cả khi lộ mật khẩu.</template>
          </p>
        </div>
        <button v-if="state && !state.enabled && !setup" class="btn btn--primary" type="button" :disabled="busy" @click="start">Bật xác thực 2 lớp</button>
      </div>

      <div v-if="setup" class="sec__setup">
        <ol class="sec__steps">
          <li>Cài <b>Google Authenticator</b>, <b>Microsoft Authenticator</b> hoặc <b>Authy</b> trên điện thoại.</li>
          <li>Trong ứng dụng chọn <b>Thêm tài khoản → Quét mã QR</b>, quét mã bên dưới. Không quét được thì chọn <b>Nhập khóa thiết lập</b> và gõ khóa bên cạnh.</li>
          <li>Nhập mã 6 số ứng dụng đang hiện để xác nhận.</li>
        </ol>
        <div class="sec__scan">
          <a v-if="phone" :href="setup.uri" class="mx-btn mx-btn--ghost sec__open">Mở ứng dụng xác thực</a>
          <BrandQR :text="setup.uri" :size="phone ? 150 : 200" />
          <div class="sec__key">
            <span>Khóa thiết lập</span>
            <code>{{ setup.secret.replace(/(.{4})/g, "$1 ").trim() }}</code>
          </div>
          <p v-if="setup.issuer" class="sec__hint">Trong ứng dụng sẽ hiện: <b>{{ setup.issuer }}</b> · {{ setup.account }}</p>
        </div>
        <form class="sec__row" @submit.prevent="enable">
          <Input v-model="code" inputmode="numeric" autocomplete="one-time-code" placeholder="Mã 6 số" maxlength="7" />
          <button class="btn btn--primary" type="submit" :disabled="busy || code.trim().length < 6">Xác nhận và bật</button>
          <button class="btn" type="button" @click="setup = null">Hủy</button>
        </form>
      </div>

      <div v-if="state?.enabled && !mode" class="sec__row">
        <button class="btn" type="button" @click="mode = 'codes'">Tạo mã khôi phục mới</button>
        <button class="btn" type="button" @click="mode = 'off'">Tắt xác thực 2 lớp</button>
      </div>
      <form v-if="mode" class="sec__confirm" @submit.prevent="confirmAction">
        <p class="sec__hint">{{ mode === "off" ? "Để tắt" : "Để tạo mã mới (mã cũ sẽ mất hiệu lực)" }}, nhập mật khẩu và một mã hiện tại (hoặc mã khôi phục).</p>
        <Field label="Mật khẩu"><Input v-model="password" type="password" autocomplete="current-password" /></Field>
        <Field label="Mã xác thực"><Input v-model="proof" autocomplete="one-time-code" placeholder="123456" /></Field>
        <div class="sec__row">
          <button class="btn btn--primary" type="submit" :disabled="busy || !password || !proof">Xác nhận</button>
          <button class="btn" type="button" @click="mode = ''">Hủy</button>
        </div>
      </form>
    </section>

    <section class="nova-card sec">
      <h3>Lưu ý</h3>
      <ul class="sec__notes">
        <li>Mã đổi mỗi 30 giây và mỗi mã chỉ dùng được một lần. Đồng hồ điện thoại phải đúng giờ (bật tự động).</li>
        <li>Đăng nhập bằng Google / Microsoft / Zalo dùng bước xác thực của chính nhà cung cấp đó, không hỏi mã này.</li>
        <li>Mất cả điện thoại lẫn mã khôi phục: nhờ quản trị viên tắt 2 lớp cho bạn, rồi bật lại.</li>
      </ul>
    </section>
  </div>
</template>
<style scoped>
.sec { display: grid; gap: 12px; }
.sec__open { width: 100%; }
.sec h3 { margin: 0; font-size: 16px; }
.sec__head { display: flex; gap: 12px; align-items: flex-start; justify-content: space-between; flex-wrap: wrap; }
.sec__hint { margin: 4px 0 0; color: var(--color-text-muted, #64748b); font-size: 14px; line-height: 1.5; }
.sec__row { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
.sec__row :deep(input) { max-width: 180px; }
.sec__setup, .sec__confirm { display: grid; gap: 14px; max-width: 520px; }
.sec__steps { margin: 0; padding-left: 20px; display: grid; gap: 6px; font-size: 14px; line-height: 1.5; }
.sec__scan { display: flex; gap: 18px; align-items: center; flex-wrap: wrap; }
.sec__key { display: grid; gap: 4px; min-width: 0; }
.sec__key span { font-size: 12px; color: var(--color-text-muted, #64748b); }
.sec__key code { font-size: 15px; letter-spacing: .04em; word-break: break-all; }
.sec__codes { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 8px; }
.sec__codes li { padding: 8px 10px; border: 1px dashed var(--color-border-default); border-radius: 8px; font-family: ui-monospace, monospace; font-size: 15px; text-align: center; }
.sec__notes { margin: 0; padding-left: 20px; display: grid; gap: 6px; font-size: 14px; line-height: 1.5; }
</style>
