<script setup lang="ts">
import { Eye, EyeOff } from "lucide"
import { useQuery } from "@tanstack/vue-query"
import { ArrowRight, LoaderCircle, Lock, ShieldCheck } from "lucide-vue-next"
import AuthLogo from "~/components/auth/AuthLogo.vue"
import AuthShell from "~/components/auth/AuthShell.vue"
import { errorMessage } from "~/lib/feedback"
import { api, ApiError } from "~/lib/api/client"

// Opened from the confirmation email. Entering the sign-up password proves the person who chose it is the one
// holding the mailbox; then the account is created and signed in.
definePageMeta({ layout: "default" })
const route = useRoute()
const session = useSessionStore()
const token = computed(() => String(route.query.token || ""))
const check = useQuery({
  queryKey: ["signup-confirm", token],
  queryFn: () => api<{ data: { email: string; display_name: string } }>(`/api/v1/auth/signup/confirm?token=${encodeURIComponent(token.value)}`),
  enabled: computed(() => token.value.length === 64),
  retry: false,
})
const invalid = computed(() => token.value.length !== 64 || check.isError.value)

const password = ref("")
const show = ref(false)
const busy = ref(false)
const error = ref("")
const dead = ref(false)
const done = ref(false)
async function confirm() {
  if (!password.value) {
    error.value = "Hãy nhập mật khẩu bạn đã đặt lúc đăng ký."
    return
  }
  busy.value = true
  error.value = ""
  try {
    await api("/api/v1/auth/signup/confirm", { method: "POST", body: { token: token.value, password: password.value } })
    done.value = true
    session.loaded = false
    await session.load(true)
    setTimeout(() => navigateTo("/dashboard"), 1200)
  } catch (err) {
    if (err instanceof ApiError && (err.code === "invalid_token" || err.code === "exists")) dead.value = true
    error.value = errorMessage(err, "Không xác nhận được")
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <AuthShell>
    <div v-if="done" class="login__card">
      <div class="login__done">
        <Mascot mood="success" :size="120" />
        <h1>Đã xác nhận email</h1>
        <p>Tài khoản của bạn đã sẵn sàng. Đang chuyển vào hệ thống…</p>
      </div>
    </div>

    <div v-else-if="check.isPending.value && !invalid" class="login__card">
      <div class="login__done">
        <Mascot mood="loading" :size="96" />
        <p>Đang kiểm tra đường dẫn…</p>
      </div>
    </div>

    <div v-else-if="invalid || dead" class="login__card">
      <div class="login__done">
        <Mascot mood="error" :size="120" />
        <h1>Đường dẫn không dùng được</h1>
        <p>{{ dead && error ? error : "Đường dẫn đã hết hạn, đã được dùng, hoặc đã có đường dẫn mới hơn gửi tới email này." }}</p>
        <p class="login__switch"><NuxtLink to="/signup">Đăng ký lại</NuxtLink> · <NuxtLink to="/auth/login">Đăng nhập</NuxtLink></p>
      </div>
    </div>

    <form v-else class="login__card" novalidate @submit.prevent="confirm">
      <AuthLogo />
      <header class="login__head">
        <h1>Xác nhận email</h1>
        <p>Chào {{ check.data.value?.data.display_name }}, nhập lại mật khẩu vừa tạo để kích hoạt <b>{{ check.data.value?.data.email }}</b>.</p>
      </header>
      <label class="login__field" :class="{ 'is-error': error }">
        <span class="login__label">Mật khẩu</span>
        <span class="login__control">
          <Lock :size="18" class="login__icon" />
          <input v-model="password" :type="show ? 'text' : 'password'" autocomplete="current-password" placeholder="Mật khẩu lúc đăng ký" autofocus />
          <button type="button" class="login__eye" :aria-label="show ? 'Ẩn mật khẩu' : 'Hiện mật khẩu'" :aria-pressed="show" @click="show = !show">
            <AnimatedIcon :icon="show ? EyeOff : Eye" :size="18" />
          </button>
        </span>
      </label>
      <Transition name="login-alert">
        <div v-if="error" class="login__alert" role="alert">{{ error }}</div>
      </Transition>
      <button type="submit" class="login__submit" :disabled="busy">
        <span class="login__submit-shine" aria-hidden="true" />
        <LoaderCircle v-if="busy" :size="18" class="login__spin" />
        <span>{{ busy ? "Đang kích hoạt…" : "Kích hoạt tài khoản" }}</span>
        <ArrowRight v-if="!busy" :size="18" class="login__arrow" />
      </button>
      <p class="login__hint" style="display: flex; gap: 8px; align-items: flex-start">
        <ShieldCheck :size="16" style="flex: none; margin-top: 1px" />
        <span>Hỏi lại mật khẩu để chắc chắn người mở thư cũng là người đã đăng ký.</span>
      </p>
    </form>
  </AuthShell>
</template>
