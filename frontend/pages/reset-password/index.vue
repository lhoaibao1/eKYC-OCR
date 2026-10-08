<script setup lang="ts">
import { Eye, EyeOff } from "lucide"
import { useQuery } from "@tanstack/vue-query"
import { ArrowRight, LoaderCircle, Lock } from "lucide-vue-next"
import AuthLogo from "~/components/auth/AuthLogo.vue"
import AuthShell from "~/components/auth/AuthShell.vue"
import { errorMessage } from "~/lib/feedback"
import { api, ApiError } from "~/lib/api/client"

definePageMeta({ layout: "default" })
const route = useRoute()
const session = useSessionStore()
const token = computed(() => String(route.query.token || ""))
const check = useQuery({
  queryKey: ["password-reset", token],
  queryFn: () => api<{ data: { email: string } }>(`/api/v1/auth/password/reset?token=${encodeURIComponent(token.value)}`),
  enabled: computed(() => token.value.length === 64),
  retry: false,
})
const invalid = computed(() => token.value.length !== 64 || check.isError.value)

const password = ref("")
const again = ref("")
const show = ref(false)
const busy = ref(false)
const error = ref("")
const dead = ref(false)
const done = ref(false)
const level = computed(() => {
  const v = password.value
  if (!v) return 0
  let score = v.length >= 8 ? 1 : 0
  if (v.length >= 12) score++
  if (/[a-z]/.test(v) && /[A-Z]/.test(v)) score++
  if (/\d/.test(v) && /[^A-Za-z0-9]/.test(v)) score++
  return Math.max(1, Math.min(4, score))
})
const levelText = ["", "Yếu", "Tạm được", "Khá", "Mạnh"]
async function submit() {
  error.value = ""
  if (password.value.length < 8) {
    error.value = "Mật khẩu tối thiểu 8 ký tự."
    return
  }
  if (password.value !== again.value) {
    error.value = "Mật khẩu nhập lại không khớp."
    return
  }
  busy.value = true
  try {
    await api("/api/v1/auth/password/reset", { method: "POST", body: { token: token.value, password: password.value } })
    done.value = true
    session.loaded = false
    await session.load(true)
    setTimeout(() => navigateTo("/dashboard"), 1200)
  } catch (err) {
    if (err instanceof ApiError && err.code === "invalid_token") dead.value = true
    error.value = errorMessage(err, "Không đặt được mật khẩu")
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
        <h1>Đã đặt mật khẩu mới</h1>
        <p>Các thiết bị khác đã được đăng xuất. Đang chuyển vào hệ thống…</p>
      </div>
    </div>
    <div v-else-if="check.isPending.value && !invalid" class="login__card">
      <div class="login__done"><Mascot mood="loading" :size="96" /><p>Đang kiểm tra đường dẫn…</p></div>
    </div>
    <div v-else-if="invalid || dead" class="login__card">
      <div class="login__done">
        <Mascot mood="error" :size="120" />
        <h1>Đường dẫn không dùng được</h1>
        <p>Đường dẫn đã hết hạn, đã được dùng, hoặc đã có đường dẫn mới hơn gửi tới email này.</p>
        <p class="login__switch"><NuxtLink to="/forgot-password">Gửi đường dẫn mới</NuxtLink> · <NuxtLink to="/auth/login">Đăng nhập</NuxtLink></p>
      </div>
    </div>
    <form v-else class="login__card" novalidate @submit.prevent="submit">
      <AuthLogo />
      <header class="login__head">
        <h1>Đặt mật khẩu mới</h1>
        <p>Cho tài khoản <b>{{ check.data.value?.data.email }}</b>.</p>
      </header>
      <label class="login__field">
        <span class="login__label">Mật khẩu mới</span>
        <span class="login__control">
          <Lock :size="18" class="login__icon" />
          <input v-model="password" :type="show ? 'text' : 'password'" autocomplete="new-password" placeholder="Tối thiểu 8 ký tự" autofocus />
          <button type="button" class="login__eye" :aria-label="show ? 'Ẩn mật khẩu' : 'Hiện mật khẩu'" :aria-pressed="show" @click="show = !show">
            <AnimatedIcon :icon="show ? EyeOff : Eye" :size="18" />
          </button>
        </span>
      </label>
      <label class="login__field">
        <span class="login__label">Nhập lại</span>
        <span class="login__control">
          <Lock :size="18" class="login__icon" />
          <input v-model="again" :type="show ? 'text' : 'password'" autocomplete="new-password" placeholder="Nhập lại mật khẩu mới" />
        </span>
      </label>
      <div v-if="password" class="login__field">
        <div class="login__meter" :data-level="level" aria-hidden="true"><span /><span /><span /><span /></div>
        <span class="login__hint">Độ mạnh: {{ levelText[level] }}.</span>
      </div>
      <Transition name="login-alert">
        <div v-if="error" class="login__alert" role="alert">{{ error }}</div>
      </Transition>
      <button type="submit" class="login__submit" :disabled="busy">
        <span class="login__submit-shine" aria-hidden="true" />
        <LoaderCircle v-if="busy" :size="18" class="login__spin" />
        <span>{{ busy ? "Đang lưu…" : "Lưu mật khẩu mới" }}</span>
        <ArrowRight v-if="!busy" :size="18" class="login__arrow" />
      </button>
    </form>
  </AuthShell>
</template>
