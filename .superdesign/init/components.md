# Components (Đối soát surface — Nuxt 4 / Vue 3 SFC, scoped CSS, lucide-vue-next icons, no component library)
Shared auth primitives used by the Đối soát login (/auth/reconcile).

### `frontend/components/auth/SignInPane.vue`
```vue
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
  <form v-if="ticket" class="login__pane" novalidate @submit.prevent="verify">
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
  <form v-else class="login__pane" novalidate @submit="submit">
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
```

### `frontend/components/auth/SocialButtons.vue`
```vue
<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { LoaderCircle } from "lucide-vue-next"
import { api } from "~/lib/api/client"

// Google / Microsoft / Zalo buttons, side by side on one row. The same flow signs in an existing account or starts sign-up for a new email.
withDefaults(defineProps<{ verb?: string; divider?: string }>(), { verb: "", divider: "hoặc dùng email" })
const providers = useQuery({
  queryKey: ["/api/v1/auth/oauth/providers"],
  queryFn: () => api<{ data: { google: boolean; microsoft: boolean; zalo?: boolean } }>("/api/v1/auth/oauth/providers"),
  staleTime: 60_000,
})
const hasGoogle = computed(() => Boolean(providers.data.value?.data.google))
const hasMicrosoft = computed(() => Boolean(providers.data.value?.data.microsoft))
const hasZalo = computed(() => Boolean(providers.data.value?.data.zalo))
const any = computed(() => hasGoogle.value || hasMicrosoft.value || hasZalo.value)
const going = ref<"" | "google" | "microsoft" | "zalo">("")
const stage = useStageStore()
function social(name: "google" | "microsoft" | "zalo") {
  going.value = name
  const label = { google: "Google", microsoft: "Microsoft", zalo: "Zalo" }[name]
  try {
    sessionStorage.setItem("hub_hello", "1") // the app greets you when the provider sends you back
  } catch {}
  void label
  window.location.href = `/api/v1/auth/oauth/${name}/start`
}
// Back from the provider's page restores this one from the cache with the overlay still up; clear it. Landing
// here again (a refused or cancelled sign-in) also means there is nobody to greet.
function reset(event?: PageTransitionEvent) {
  if (event && !event.persisted) return
  going.value = ""
  stage.hide()
  try {
    sessionStorage.removeItem("hub_hello")
  } catch {}
}
onMounted(() => {
  reset()
  window.addEventListener("pageshow", reset)
})
onBeforeUnmount(() => window.removeEventListener("pageshow", reset))
</script>
<template>
    <div v-if="any" class="login__social">
      <button v-if="hasGoogle" type="button" class="login__sso login__sso--google" :title="`${verb || 'Tiếp tục với '}Google`" :disabled="Boolean(going)" @click="social('google')">
        <span class="login__sso-mark" aria-hidden="true">
          <LoaderCircle v-if="going === 'google'" :size="18" class="login__spin" />
          <svg v-else viewBox="0 0 48 48">
            <path fill="#FFC107" d="M43.6 20.5H42V20H24v8h11.3C33.7 32.7 29.2 36 24 36c-6.6 0-12-5.4-12-12s5.4-12 12-12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 12.9 4 4 12.9 4 24s8.9 20 20 20 20-8.9 20-20c0-1.3-.1-2.4-.4-3.5z" />
            <path fill="#FF3D00" d="m6.3 14.7 6.6 4.8C14.7 15.1 19 12 24 12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 16.3 4 9.7 8.3 6.3 14.7z" />
            <path fill="#4CAF50" d="M24 44c5.2 0 9.9-2 13.4-5.2l-6.2-5.2C29.2 35.1 26.7 36 24 36c-5.2 0-9.6-3.3-11.3-8l-6.5 5C9.5 39.6 16.2 44 24 44z" />
            <path fill="#1976D2" d="M43.6 20.5H42V20H24v8h11.3c-.8 2.2-2.2 4.2-4.1 5.6l6.2 5.2C37 39.2 44 34 44 24c0-1.3-.1-2.4-.4-3.5z" />
          </svg>
        </span>
        <span class="login__sso-label">Google</span>
      </button>
      <button v-if="hasMicrosoft" type="button" class="login__sso login__sso--ms" :title="`${verb || 'Tiếp tục với '}Microsoft`" :disabled="Boolean(going)" @click="social('microsoft')">
        <span class="login__sso-mark" aria-hidden="true">
          <LoaderCircle v-if="going === 'microsoft'" :size="18" class="login__spin" />
          <svg v-else viewBox="0 0 21 21">
            <rect x="1" y="1" width="9" height="9" fill="#F25022" />
            <rect x="11" y="1" width="9" height="9" fill="#7FBA00" />
            <rect x="1" y="11" width="9" height="9" fill="#00A4EF" />
            <rect x="11" y="11" width="9" height="9" fill="#FFB900" />
          </svg>
        </span>
        <span class="login__sso-label">Microsoft</span>
      </button>
      <button v-if="hasZalo" type="button" class="login__sso login__sso--zalo" :title="`${verb || 'Tiếp tục với '}Zalo`" :disabled="Boolean(going)" @click="social('zalo')">
        <span class="login__sso-mark" aria-hidden="true">
          <LoaderCircle v-if="going === 'zalo'" :size="18" class="login__spin" />
          <svg v-else viewBox="0 0 48 48">
            <rect width="48" height="48" rx="12" fill="#0068FF" />
            <text x="24" y="29.5" text-anchor="middle" font-family="Arial, Helvetica, sans-serif" font-weight="700" font-size="14" fill="#fff">Zalo</text>
          </svg>
        </span>
        <span class="login__sso-label">Zalo</span>
      </button>
    </div>
    <div v-if="any" class="login__or"><span>{{ divider }}</span></div>
</template>
```

### `frontend/components/auth/ForgotPane.vue`
```vue
<script setup lang="ts">
import { ArrowRight, LoaderCircle, Mail } from "lucide-vue-next"
import { errorMessage } from "~/lib/feedback"
import { api } from "~/lib/api/client"

const props = defineProps<{ email?: string; enabled: boolean; plain?: boolean }>()
const emit = defineEmits<{ back: [] }>()
const email = ref(props.email || "")
watch(() => props.email, (v) => {
  if (v && !email.value) email.value = v
})
const busy = ref(false)
const error = ref("")
const sentTo = ref("")
async function submit() {
  const value = email.value.trim().toLowerCase()
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value)) {
    error.value = "Email không hợp lệ."
    return
  }
  busy.value = true
  error.value = ""
  try {
    await api("/api/v1/auth/password/forgot", { method: "POST", body: { email: value } })
    sentTo.value = value
  } catch (err) {
    error.value = errorMessage(err, "Không gửi được")
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div v-if="!enabled" class="login__pane">
    <div class="login__done">
      <p>Chưa bật đặt lại mật khẩu qua email. Hãy liên hệ quản trị viên để được cấp lại mật khẩu.</p>
    </div>
  </div>
  <div v-else-if="sentTo" class="login__pane">
    <div class="login__done">
      <Mascot v-if="!plain" mood="success" :size="112" />
      <h1>Kiểm tra hộp thư</h1>
      <p>Nếu <strong>{{ sentTo }}</strong> có tài khoản, chúng tôi đã gửi đường dẫn đặt lại mật khẩu. Đường dẫn có hiệu lực 1 giờ và chỉ dùng được một lần.</p>
      <p class="login__switch"><button type="button" class="login__linkbtn" @click="sentTo = ''">Gửi lại</button> · <button type="button" class="login__linkbtn" @click="emit('back')">Về đăng nhập</button></p>
    </div>
  </div>
  <form v-else class="login__pane" novalidate @submit.prevent="submit">
    <label class="login__field" :class="{ 'is-error': error }">
      <span class="login__label">Email</span>
      <span class="login__control">
        <Mail :size="18" class="login__icon" />
        <input v-model="email" type="text" inputmode="email" autocomplete="email" spellcheck="false" placeholder="ban@congty.vn" />
      </span>
    </label>
    <Transition name="login-alert">
      <div v-if="error" class="login__alert" role="alert">{{ error }}</div>
    </Transition>
    <button type="submit" class="login__submit" :disabled="busy">
      <span class="login__submit-shine" aria-hidden="true" />
      <LoaderCircle v-if="busy" :size="18" class="login__spin" />
      <span>{{ "Gửi đường dẫn đặt lại" }}</span>
      <ArrowRight v-if="!busy" :size="18" class="login__arrow" />
    </button>
  </form>
</template>
```

### `frontend/components/bi/BiSelect.vue`
```vue
<script setup lang="ts">
import BiSlicer,{type SlicerOption} from './BiSlicer.vue'
const model=defineModel<string>({default:''})
withDefaults(defineProps<{label:string;options:SlicerOption[];placeholder?:string;disabled?:boolean;clearable?:boolean;showLabel?:boolean}>(),{placeholder:'Chọn…',disabled:false,clearable:false,showLabel:false})
</script>
<template><div class="bi-select-wrap" :class="{'bi-select-wrap--clear':clearable&&model}"><BiSlicer class="bi-select" :class="{'bi-select--label':showLabel}" :label="label" :options="options" :model-value="model?[model]:[]" :multiple="false" :clearable="false" :placeholder="placeholder" :disabled="disabled" @update:model-value="model=$event[0]||''"/><button v-if="clearable&&model" type="button" class="bi-select-clear" :disabled="disabled" :aria-label="`Xóa lựa chọn ${label}`" @click="model=''">×</button></div></template>
<style>.bi-select-wrap{position:relative;min-width:140px}.bi-select{min-width:0}.bi-select:not(.bi-select--label)>.bi-slicer__label{display:none}.frm .bi-select-wrap{width:100%}.frm-inline .bi-select-wrap{width:180px}.bi-select-clear{position:absolute;right:26px;bottom:4px;height:24px!important;width:23px;border:0!important;background:#fff!important;padding:0!important;color:#605e5c!important;font-size:19px!important;cursor:pointer}.bi-select-wrap--clear .bi-slicer__trigger>span{margin-right:20px}.bi-pager .bi-select-wrap{min-width:100px;width:110px}</style>
```
