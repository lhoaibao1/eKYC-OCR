<script setup lang="ts">
import { rememberedRef } from "~/lib/inviteRef"
import { useQuery } from "@tanstack/vue-query"
import { ArrowRight, BadgeCheck, CircleAlert, LoaderCircle, Mail, Phone, Ticket, User } from "lucide-vue-next"
import { errorMessage } from "~/lib/feedback"
import { api, ApiError } from "~/lib/api/client"

// Finish an account after Google/Microsoft proved the email: name and email come from the provider,
// the person adds a phone and (optionally) a referral code. No password and no confirmation email.
const emit = defineEmits<{ cancel: [] }>()
const route = useRoute()
const session = useSessionStore()
const pending = useQuery({
  queryKey: ["/api/v1/auth/sso/pending"],
  queryFn: () => api<{ data: { provider: "google" | "microsoft"; email: string; name: string } }>("/api/v1/auth/sso/pending"),
  retry: false,
})
const providerName = computed(() => (pending.data.value?.data.provider === "microsoft" ? "Microsoft" : "Google"))
const name = ref("")
const phone = ref("")
const referral = ref(String(route.query.ref || rememberedRef()))
watch(() => pending.data.value?.data.name, (v) => {
  if (v && !name.value) name.value = v
}, { immediate: true })

const refState = ref<{ kind: "idle" | "wait" | "ok" | "bad"; name?: string }>({ kind: "idle" })
let refTimer: ReturnType<typeof setTimeout> | undefined
watch(referral, (value) => {
  clearTimeout(refTimer)
  const code = (value || "").trim().toUpperCase()
  if (code.length < 2) {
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

const errors = reactive({ name: "", phone: "", referral: "" })
const formError = ref("")
const busy = ref(false)
async function submit() {
  errors.name = name.value.trim() ? "" : "Hãy nhập họ tên"
  errors.phone = /^(\+?84|0)[1-9]\d{8}$/.test(phone.value.replace(/[\s.\-()]/g, "")) ? "" : "Số điện thoại không hợp lệ"
  errors.referral = referral.value.trim() && refState.value.kind === "bad" ? "Mã không đúng hoặc không phải của TeamLead / AM" : ""
  if (errors.name || errors.phone || errors.referral) return
  busy.value = true
  formError.value = ""
  try {
    await api("/api/v1/auth/sso/complete", { method: "POST", body: { display_name: name.value, phone: phone.value, referral_code: referral.value } })
    session.loaded = false
    await session.load(true)
    await navigateTo("/dashboard")
  } catch (err) {
    if (err instanceof ApiError && err.message === "referral code not found") errors.referral = "Mã không đúng hoặc không phải của TeamLead / AM"
    else formError.value = errorMessage(err, "Không tạo được tài khoản")
  } finally {
    busy.value = false
  }
}
async function cancel() {
  await api("/api/v1/auth/sso/pending", { method: "DELETE" }).catch(() => {})
  emit("cancel")
}
</script>
<template>
  <div v-if="pending.isPending.value" class="login__pane"><div class="login__done"><Mascot mood="loading" :size="96" /></div></div>
  <div v-else-if="pending.isError.value" class="login__pane">
    <div class="login__done">
      <p>Phiên đăng nhập với Google/Microsoft đã hết hạn. Hãy bấm lại nút Google hoặc Microsoft.</p>
      <p class="login__switch"><button type="button" class="login__linkbtn" @click="emit('cancel')">Quay lại</button></p>
    </div>
  </div>
  <form v-else class="login__pane" novalidate @submit.prevent="submit">
    <div class="login__alert login__alert--info login__sso-note">
      <BadgeCheck :size="18" />
      <span>Đã xác minh qua <b>{{ providerName }}</b>. Bổ sung vài thông tin là xong, không cần mật khẩu.</span>
    </div>
    <label class="login__field">
      <span class="login__label">Email</span>
      <span class="login__control login__control--locked">
        <Mail :size="18" class="login__icon" />
        <input :value="pending.data.value?.data.email" type="text" readonly aria-readonly="true" />
      </span>
    </label>
    <div class="login__row2">
      <label class="login__field" :class="{ 'is-error': errors.name }">
        <span class="login__label">Họ tên<span class="login__req">*</span></span>
        <span class="login__control">
          <User :size="18" class="login__icon" />
          <input v-model="name" type="text" autocomplete="name" maxlength="100" placeholder="Nguyễn Văn A" />
        </span>
        <span v-if="errors.name" class="login__err">{{ errors.name }}</span>
      </label>
      <label class="login__field" :class="{ 'is-error': errors.phone }">
        <span class="login__label">Số điện thoại<span class="login__req">*</span></span>
        <span class="login__control">
          <Phone :size="18" class="login__icon" />
          <input v-model="phone" type="tel" inputmode="tel" autocomplete="tel" maxlength="16" placeholder="09xx xxx xxx" />
        </span>
        <span v-if="errors.phone" class="login__err">{{ errors.phone }}</span>
      </label>
    </div>
    <label class="login__field" :class="{ 'is-error': errors.referral }">
      <span class="login__label">Mã giới thiệu<span class="login__opt">(không bắt buộc)</span></span>
      <span class="login__control">
        <Ticket :size="18" class="login__icon" />
        <input v-model="referral" class="login__code" type="text" autocomplete="off" spellcheck="false" maxlength="20" placeholder="Mã nhân viên TeamLead / AM" />
      </span>
      <span v-if="errors.referral" class="login__err">{{ errors.referral }}</span>
      <span v-else-if="refState.kind === 'ok'" class="login__ref login__ref--ok"><BadgeCheck :size="15" /> Người giới thiệu: <b>{{ refState.name }}</b></span>
      <span v-else-if="refState.kind === 'bad'" class="login__ref login__ref--bad"><CircleAlert :size="15" /> Mã không đúng hoặc không phải của TeamLead / AM</span>
      <span v-else-if="refState.kind === 'wait'" class="login__ref login__ref--wait"><LoaderCircle :size="15" class="login__spin" /> Đang kiểm tra mã…</span>
    </label>
    <Transition name="login-alert">
      <div v-if="formError" class="login__alert" role="alert">{{ formError }}</div>
    </Transition>
    <button type="submit" class="login__submit" :disabled="busy">
      <span class="login__submit-shine" aria-hidden="true" />
      <LoaderCircle v-if="busy" :size="18" class="login__spin" />
      <span>{{ "Hoàn tất và vào hệ thống" }}</span>
      <ArrowRight v-if="!busy" :size="18" class="login__arrow" />
    </button>
    <p class="login__switch"><button type="button" class="login__linkbtn" @click="cancel">Không phải tôi, dùng cách khác</button></p>
  </form>
</template>
