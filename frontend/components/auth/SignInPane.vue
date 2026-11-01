<script setup lang="ts">
import { Eye, EyeOff } from "lucide"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { ArrowRight, LoaderCircle, Lock, Mail } from "lucide-vue-next"
import SocialButtons from "~/components/auth/SocialButtons.vue"
import { loginSchema } from "~/schemas/auth"
import { errorMessage } from "~/lib/feedback"
import { api, ApiError } from "~/lib/api/client"

const props = withDefaults(defineProps<{ email?: string; resetEnabled: boolean; redirectTo?: string; hideEmail?: boolean; hideSocial?: boolean; quiet?: boolean }>(),{redirectTo:'/dashboard'})
const emit = defineEmits<{ forgot: [email: string] }>()
const session = useSessionStore()
const route = useRoute()

const oauthErrors: Record<string, string> = {
  disabled: "Đăng nhập bằng tài khoản này chưa được bật.",
  state: "Phiên đăng nhập đã hết hạn. Hãy thử lại.",
  cancelled: "Bạn đã hủy đăng nhập.",
  exchange: "Không xác minh được tài khoản với nhà cung cấp. Hãy thử lại.",
  not_linked: "Tài khoản này chưa được liên kết. Đăng nhập bằng mật khẩu, rồi vào Tài khoản → Đăng nhập liên kết để nối.",
  no_account: "Email này chưa có tài khoản và hiện chưa mở đăng ký.",
  domain: "Đăng nhập Microsoft chỉ dành cho email công ty. Hãy dùng tài khoản nội bộ hoặc Google.",
}
const showPassword = ref(false)
const formError = ref(oauthErrors[String(route.query.oauth_error || "")] || (route.query.reason === "idle" ? "Bạn đã được đăng xuất vì không hoạt động một thời gian. Hãy đăng nhập lại." : ""))
const unverified = ref("")
const resent = ref(false)
const { handleSubmit, errors, defineField, isSubmitting } = useForm({
  validationSchema: toTypedSchema(loginSchema),
  initialValues: { email: props.email || String(route.query.email || ""), password: "" },
})
const [email, emailAttrs] = defineField("email")
const [password, passwordAttrs] = defineField("password")
// No loading animation and no waiting on purpose (owner, 2026-10-07: "dẹp luôn hiệu ứng loading"): the dashboard
// opens as soon as the sign-in is accepted; only a refusal shows the worried robot.
const stage = useStageStore()
const submit = handleSubmit(async (values) => {
  formError.value = ""
  unverified.value = ""
  const shown = Promise.resolve()
  try {
    const res = await api<{ data: { two_factor?: boolean; ticket?: string } }>("/api/v1/auth/login", { method: "POST", body: values })
    if (res.data.two_factor && res.data.ticket) {
      // Right password, but this account has a second step: ask for the code before anything opens.
      await shown
      stage.hide()
      ticket.value = res.data.ticket
      code.value = ""
      await nextTick()
      codeInput.value?.focus()
      return
    }
    await welcome(shown)
  } catch (err) {
    await shown
    if (err instanceof ApiError && err.code === "email_unverified") {
      stage.hide()
      unverified.value = values.email.trim().toLowerCase()
      resent.value = false
      return
    }
    formError.value = errorMessage(err, "Không đăng nhập được")
    if(!props.quiet)await stage.flash({ mood: "error", title: "Chưa đăng nhập được", text: formError.value }, 2200)
  }
})
async function welcome(shown: Promise<unknown>) {
  session.loaded = false
  await session.load(true)
  await shown
  if(props.redirectTo==='/bi')useTenantStore().reset()
  await navigateTo(props.redirectTo)
}

// Second step: the 6-digit code from the authenticator app, or a recovery code.
const ticket = ref("")
const code = ref("")
const codeInput = ref<HTMLInputElement | null>(null)
const checking = ref(false)
async function verify() {
  if (!code.value.trim() || checking.value) return
  checking.value = true
  formError.value = ""
  try {
    await api("/api/v1/auth/login/2fa", { method: "POST", body: { ticket: ticket.value, code: code.value } })
    await welcome(Promise.resolve())
  } catch (err) {
    if (err instanceof ApiError && (err.code === "ticket_expired" || err.code === "too_many")) {
      if (err.code === "ticket_expired") ticket.value = ""
    }
    formError.value = errorMessage(err, "Không xác thực được")
    code.value = ""
    codeInput.value?.focus()
  } finally {
    checking.value = false
  }
}
function backToPassword() {
  ticket.value = ""
  code.value = ""
  formError.value = ""
}

const resending = ref(false)
async function resend() {
  resending.value = true
  try {
    await api("/api/v1/auth/signup/resend", { method: "POST", body: { email: unverified.value } })
    resent.value = true
  } catch (err) {
    formError.value = errorMessage(err, "Không gửi lại được")
  } finally {
    resending.value = false
  }
}
</script>
<template>
  <form v-if="ticket" class="login__pane" novalidate :aria-busy="checking" @submit.prevent="verify">
    <p class="login__help">Mở ứng dụng xác thực (Google Authenticator, Microsoft Authenticator, Authy…) và nhập mã 6 số của <b>3RDHub Vietnam</b>. Mất điện thoại? Nhập một mã khôi phục.</p>
    <label class="login__field">
      <span class="login__label">Mã xác thực</span>
      <span class="login__control">
        <Lock :size="18" class="login__icon" />
        <input ref="codeInput" v-model="code" type="text" inputmode="text" autocomplete="one-time-code" spellcheck="false" maxlength="12" placeholder="123456" />
      </span>
    </label>
    <Transition name="login-alert">
      <div v-if="formError" class="login__alert" role="alert">{{ formError }}</div>
    </Transition>
    <button type="submit" class="login__submit" :disabled="checking || !code.trim()">
      <span class="login__submit-shine" aria-hidden="true" />
      <LoaderCircle v-if="checking" :size="18" class="login__spin" />
      <span>{{ "Xác nhận" }}</span>
      <ArrowRight v-if="!checking" :size="18" class="login__arrow" />
    </button>
    <button type="button" class="login__forgot login__linkbtn" @click="backToPassword">Quay lại</button>
  </form>
  <form v-else class="login__pane" novalidate :aria-busy="isSubmitting" @submit="submit">
    <SocialButtons v-if="!hideSocial" />

    <label v-if="!hideEmail" class="login__field" :class="{ 'is-error': errors.email }">
      <span class="login__label">Email</span>
      <span class="login__control">
        <Mail :size="18" class="login__icon" />
        <input v-model="email" v-bind="emailAttrs" type="text" inputmode="email" autocomplete="username" spellcheck="false" placeholder="ban@congty.vn" :aria-invalid="Boolean(errors.email)" />
      </span>
      <span v-if="errors.email" class="login__err">{{ errors.email }}</span>
    </label>

    <label class="login__field" :class="{ 'is-error': errors.password }">
      <span class="login__label login__label--row">
        Mật khẩu
        <button v-if="resetEnabled" type="button" class="login__forgot login__linkbtn" @click.prevent="emit('forgot', email || '')">Quên mật khẩu?</button>
      </span>
      <span class="login__control">
        <Lock :size="18" class="login__icon" />
        <input v-model="password" v-bind="passwordAttrs" :type="showPassword ? 'text' : 'password'" autocomplete="current-password" placeholder="Nhập mật khẩu" :aria-invalid="Boolean(errors.password)" />
        <button type="button" class="login__eye" :aria-label="showPassword ? 'Ẩn mật khẩu' : 'Hiện mật khẩu'" :aria-pressed="showPassword" @click="showPassword = !showPassword">
          <AnimatedIcon :icon="showPassword ? EyeOff : Eye" :size="18" />
        </button>
      </span>
      <span v-if="errors.password" class="login__err">{{ errors.password }}</span>
    </label>

    <Transition name="login-alert">
      <div v-if="unverified" class="login__alert login__alert--info" role="status">
        Email này chưa được xác nhận. Hãy mở thư xác nhận chúng tôi đã gửi tới <b>{{ unverified }}</b>.
        <template v-if="resent"> Đã gửi lại thư.</template>
        <template v-else>
          Không thấy thư?
          <button type="button" class="login__linkbtn" :disabled="resending" @click="resend">{{ "Gửi lại" }}</button>
        </template>
      </div>
      <div v-else-if="formError" class="login__alert" role="alert">{{ formError }}</div>
    </Transition>

    <button type="submit" class="login__submit" :disabled="isSubmitting">
      <span class="login__submit-shine" aria-hidden="true" />
      <LoaderCircle v-if="isSubmitting" :size="18" class="login__spin" />
      <span>{{ "Đăng nhập" }}</span>
      <ArrowRight v-if="!isSubmitting" :size="18" class="login__arrow" />
    </button>
    <p v-if="!resetEnabled" class="login__help">Quên mật khẩu? Liên hệ quản trị viên để được cấp lại.</p>
  </form>
</template>
