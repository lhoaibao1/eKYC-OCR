<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { ArrowRight, LoaderCircle, MailCheck } from "lucide-vue-next"
import AuthLogo from "~/components/auth/AuthLogo.vue"
import AuthShell from "~/components/auth/AuthShell.vue"
import { errorMessage } from "~/lib/feedback"
import { api } from "~/lib/api/client"

// Opened from the "confirm your new email" mail. The password was checked when the change was asked for;
// opening the link proves the new mailbox, so one click finishes it.
definePageMeta({ layout: "default" })
const route = useRoute()
const session = useSessionStore()
const token = computed(() => String(route.query.token || ""))
const check = useQuery({
  queryKey: ["email-change", token],
  queryFn: () => api<{ data: { email: string } }>(`/api/v1/auth/email-change?token=${encodeURIComponent(token.value)}`),
  enabled: computed(() => token.value.length === 64),
  retry: false,
})
const invalid = computed(() => token.value.length !== 64 || check.isError.value)
const busy = ref(false)
const error = ref("")
const done = ref("")
async function confirm() {
  busy.value = true
  error.value = ""
  try {
    const res = await api<{ data: { email: string } }>("/api/v1/auth/email-change", { method: "POST", body: { token: token.value } })
    done.value = res.data.email
    await session.load(true)
  } catch (err) {
    error.value = errorMessage(err, "Không đổi được email")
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
        <h1>Đã đổi email</h1>
        <p>Từ giờ bạn đăng nhập bằng <b>{{ done }}</b>.</p>
        <p class="login__switch"><NuxtLink :to="session.user ? '/dashboard' : '/auth/login'">{{ session.user ? "Vào hệ thống" : "Đăng nhập" }}</NuxtLink></p>
      </div>
    </div>

    <div v-else-if="check.isPending.value && !invalid" class="login__card">
      <div class="login__done">
        <Mascot mood="loading" :size="96" />
        <p>Đang kiểm tra đường dẫn…</p>
      </div>
    </div>

    <div v-else-if="invalid" class="login__card">
      <div class="login__done">
        <Mascot mood="error" :size="120" />
        <h1>Đường dẫn không dùng được</h1>
        <p>Đường dẫn đã hết hạn, đã được dùng, hoặc bạn đã yêu cầu đổi sang email khác sau đó. Email đăng nhập vẫn giữ như cũ.</p>
        <p class="login__switch"><NuxtLink to="/auth/login">Đăng nhập</NuxtLink></p>
      </div>
    </div>

    <form v-else class="login__card" novalidate @submit.prevent="confirm">
      <AuthLogo />
      <header class="login__head">
        <h1>Xác nhận email mới</h1>
        <p>Bấm nút dưới để dùng <b>{{ check.data.value?.data.email }}</b> làm email đăng nhập.</p>
      </header>
      <Transition name="login-alert">
        <div v-if="error" class="login__alert" role="alert">{{ error }}</div>
      </Transition>
      <button type="submit" class="login__submit" :disabled="busy">
        <span class="login__submit-shine" aria-hidden="true" />
        <LoaderCircle v-if="busy" :size="18" class="login__spin" />
        <MailCheck v-else :size="18" />
        <span>{{ busy ? "Đang đổi…" : "Xác nhận email mới" }}</span>
        <ArrowRight v-if="!busy" :size="18" class="login__arrow" />
      </button>
    </form>
  </AuthShell>
</template>
