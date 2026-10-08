<script setup lang="ts">
import { Eye, EyeOff } from "lucide"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { ArrowRight, BadgeCheck, CircleAlert, LoaderCircle, Lock, Mail, Phone, Ticket, User } from "lucide-vue-next"
import SocialButtons from "~/components/auth/SocialButtons.vue"
import { signupSchema } from "~/schemas/auth"
import { errorMessage } from "~/lib/feedback"
import { api, ApiError } from "~/lib/api/client"

const props = defineProps<{ enabled: boolean; refCode?: string }>()
const emit = defineEmits<{ back: [] }>()
const look = useAppearance()
const brand = computed(() => look.data.value?.data.product_name || "3RDVN HUB")

const showPassword = ref(false)
const formError = ref("")
const sentTo = ref("")
const { handleSubmit, errors, defineField, isSubmitting, setFieldError } = useForm({
  validationSchema: toTypedSchema(signupSchema),
  initialValues: { display_name: "", phone: "", email: "", password: "", confirm: "", referral_code: props.refCode || "" },
})
const [name, nameAttrs] = defineField("display_name")
const [phone, phoneAttrs] = defineField("phone")
const [email, emailAttrs] = defineField("email")
const [password, passwordAttrs] = defineField("password")
const [confirm, confirmAttrs] = defineField("confirm")
const [referral, referralAttrs] = defineField("referral_code")

// Show whose code it is while the person types it.
const refState = ref<{ kind: "idle" | "wait" | "ok" | "bad"; name?: string }>({ kind: "idle" })
let refTimer: ReturnType<typeof setTimeout> | undefined
watch(referral, (value) => {
  clearTimeout(refTimer)
  const code = (value || "").replace(/[\s-]/g, "").toUpperCase()
  if (code.length < 4) {
    refState.value = { kind: "idle" }
    return
  }
  refState.value = { kind: "wait" }
  refTimer = setTimeout(async () => {
    try {
      const res = await api<{ data: { name: string } }>(`/api/v1/auth/signup/referrer?code=${encodeURIComponent(code)}`)
      refState.value = { kind: "ok", name: res.data.name }
    } catch {
      refState.value = { kind: "bad" }
    }
  }, 400)
}, { immediate: true })
onBeforeUnmount(() => clearTimeout(refTimer))

const level = computed(() => {
  const v = password.value || ""
  if (!v) return 0
  let score = v.length >= 8 ? 1 : 0
  if (v.length >= 12) score++
  if (/[a-z]/.test(v) && /[A-Z]/.test(v)) score++
  if (/\d/.test(v) && /[^A-Za-z0-9]/.test(v)) score++
  return Math.max(1, Math.min(4, score))
})
const levelText = ["", "Yếu", "Tạm được", "Khá", "Mạnh"]

const submit = handleSubmit(async (values) => {
  formError.value = ""
  if (values.referral_code.trim() && refState.value.kind === "bad") {
    setFieldError("referral_code", "Mã giới thiệu không tồn tại")
    return
  }
  try {
    await api("/api/v1/auth/signup", {
      method: "POST",
      body: { display_name: values.display_name, phone: values.phone, email: values.email, password: values.password, referral_code: values.referral_code },
    })
    sentTo.value = values.email.trim().toLowerCase()
    startCooldown()
  } catch (err) {
    if (err instanceof ApiError && err.message.startsWith("referral code")) {
      setFieldError("referral_code", errorMessage(err, "Mã giới thiệu không hợp lệ"))
      return
    }
    if (err instanceof ApiError && err.message === "phone number is invalid") {
      setFieldError("phone", "Số điện thoại không hợp lệ")
      return
    }
    formError.value = errorMessage(err, "Không tạo được tài khoản")
  }
})

const cooldown = ref(0)
let timer: ReturnType<typeof setInterval> | undefined
function startCooldown() {
  cooldown.value = 60
  clearInterval(timer)
  timer = setInterval(() => {
    cooldown.value -= 1
    if (cooldown.value <= 0) clearInterval(timer)
  }, 1000)
}
onBeforeUnmount(() => clearInterval(timer))
const resending = ref(false)
const resendNote = ref("")
async function resend() {
  resending.value = true
  resendNote.value = ""
  try {
    await api("/api/v1/auth/signup/resend", { method: "POST", body: { email: sentTo.value } })
    resendNote.value = "Đã gửi lại thư."
    startCooldown()
  } catch (err) {
    resendNote.value = errorMessage(err, "Không gửi lại được")
  } finally {
    resending.value = false
  }
}
</script>
<template>
  <div v-if="!enabled" class="login__pane">
    <div class="login__done">
      <p>{{ brand }} hiện chưa nhận đăng ký mới. Hãy liên hệ quản trị viên để được cấp tài khoản.</p>
    </div>
  </div>

  <div v-else-if="sentTo" class="login__pane">
    <div class="login__done">
      <Mascot mood="success" :size="112" />
      <h1>Kiểm tra hộp thư của bạn</h1>
      <p>Chúng tôi đã gửi đường dẫn xác nhận tới <strong>{{ sentTo }}</strong>. Đường dẫn có hiệu lực trong 24 giờ.</p>
      <ol class="login__steps">
        <li><b>1</b><span>Mở thư xác nhận. Không thấy thì xem mục Spam hoặc Quảng cáo.</span></li>
        <li><b>2</b><span>Bấm <strong>Xác nhận email</strong>, rồi nhập lại mật khẩu vừa tạo.</span></li>
      </ol>
      <p class="login__switch">
        Chưa nhận được?
        <button type="button" class="login__linkbtn" :disabled="cooldown > 0 || resending" @click="resend">
          {{ resending ? "Đang gửi…" : cooldown > 0 ? `Gửi lại sau ${cooldown}s` : "Gửi lại thư" }}
        </button>
      </p>
      <p v-if="resendNote" class="login__hint" role="status">{{ resendNote }}</p>
      <p class="login__switch"><button type="button" class="login__linkbtn" @click="sentTo = ''">Dùng email khác</button> · <button type="button" class="login__linkbtn" @click="emit('back')">Về đăng nhập</button></p>
    </div>
  </div>

  <form v-else class="login__pane" novalidate @submit="submit">
    <SocialButtons verb="Tạo bằng " divider="hoặc điền thông tin" />
    <div class="login__row2">
      <label class="login__field" :class="{ 'is-error': errors.display_name }">
        <span class="login__label">Họ tên<span class="login__req">*</span></span>
        <span class="login__control">
          <User :size="18" class="login__icon" />
          <input v-model="name" v-bind="nameAttrs" type="text" autocomplete="name" placeholder="Nguyễn Văn A" maxlength="100" />
        </span>
        <span v-if="errors.display_name" class="login__err">{{ errors.display_name }}</span>
      </label>
      <label class="login__field" :class="{ 'is-error': errors.phone }">
        <span class="login__label">Số điện thoại<span class="login__req">*</span></span>
        <span class="login__control">
          <Phone :size="18" class="login__icon" />
          <input v-model="phone" v-bind="phoneAttrs" type="tel" inputmode="tel" autocomplete="tel" placeholder="09xx xxx xxx" maxlength="16" />
        </span>
        <span v-if="errors.phone" class="login__err">{{ errors.phone }}</span>
      </label>
    </div>

    <label class="login__field" :class="{ 'is-error': errors.email }">
      <span class="login__label">Email<span class="login__req">*</span></span>
      <span class="login__control">
        <Mail :size="18" class="login__icon" />
        <input v-model="email" v-bind="emailAttrs" type="text" inputmode="email" autocomplete="email" spellcheck="false" placeholder="ban@congty.vn" />
      </span>
      <span v-if="errors.email" class="login__err">{{ errors.email }}</span>
    </label>

    <div class="login__row2">
      <label class="login__field" :class="{ 'is-error': errors.password }">
        <span class="login__label">Mật khẩu<span class="login__req">*</span></span>
        <span class="login__control">
          <Lock :size="18" class="login__icon" />
          <input v-model="password" v-bind="passwordAttrs" :type="showPassword ? 'text' : 'password'" autocomplete="new-password" placeholder="Ít nhất 8 ký tự" />
          <button type="button" class="login__eye" :aria-label="showPassword ? 'Ẩn mật khẩu' : 'Hiện mật khẩu'" :aria-pressed="showPassword" @click="showPassword = !showPassword">
            <AnimatedIcon :icon="showPassword ? EyeOff : Eye" :size="18" />
          </button>
        </span>
        <span v-if="errors.password" class="login__err">{{ errors.password }}</span>
      </label>
      <label class="login__field" :class="{ 'is-error': errors.confirm }">
        <span class="login__label">Nhập lại<span class="login__req">*</span></span>
        <span class="login__control">
          <Lock :size="18" class="login__icon" />
          <input v-model="confirm" v-bind="confirmAttrs" :type="showPassword ? 'text' : 'password'" autocomplete="new-password" placeholder="Nhập lại mật khẩu" />
        </span>
        <span v-if="errors.confirm" class="login__err">{{ errors.confirm }}</span>
      </label>
    </div>
    <div v-if="password" class="login__meter" :data-level="level" :title="`Độ mạnh: ${levelText[level]}`" aria-hidden="true"><span /><span /><span /><span /></div>

    <label class="login__field" :class="{ 'is-error': errors.referral_code }">
      <span class="login__label">
        Mã giới thiệu<span class="login__opt">(không bắt buộc)</span>
      </span>
      <span class="login__control">
        <Ticket :size="18" class="login__icon" />
        <input v-model="referral" v-bind="referralAttrs" class="login__code" type="text" autocomplete="off" spellcheck="false" maxlength="16" placeholder="Mã nhân viên TeamLead / AM" />
      </span>
      <span v-if="errors.referral_code" class="login__err">{{ errors.referral_code }}</span>
      <span v-else-if="refState.kind === 'ok'" class="login__ref login__ref--ok"><BadgeCheck :size="15" /> Người giới thiệu: <b>{{ refState.name }}</b></span>
      <span v-else-if="refState.kind === 'bad'" class="login__ref login__ref--bad"><CircleAlert :size="15" /> Mã không đúng hoặc không phải của TeamLead / AM</span>
      <span v-else-if="refState.kind === 'wait'" class="login__ref login__ref--wait"><LoaderCircle :size="15" class="login__spin" /> Đang kiểm tra mã…</span>
      <span v-else class="login__hint">Nếu có, người giới thiệu sẽ quản lý tài khoản của bạn.</span>
    </label>

    <Transition name="login-alert">
      <div v-if="formError" class="login__alert" role="alert">{{ formError }}</div>
    </Transition>

    <button type="submit" class="login__submit" :disabled="isSubmitting">
      <span class="login__submit-shine" aria-hidden="true" />
      <LoaderCircle v-if="isSubmitting" :size="18" class="login__spin" />
      <span>{{ isSubmitting ? "Đang tạo tài khoản…" : "Tạo tài khoản" }}</span>
      <ArrowRight v-if="!isSubmitting" :size="18" class="login__arrow" />
    </button>
  </form>
</template>
