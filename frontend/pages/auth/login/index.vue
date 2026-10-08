<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import AuthLogo from "~/components/auth/AuthLogo.vue"
import AuthShell from "~/components/auth/AuthShell.vue"
import ForgotPane from "~/components/auth/ForgotPane.vue"
import SignInPane from "~/components/auth/SignInPane.vue"
import SignUpPane from "~/components/auth/SignUpPane.vue"
import SsoSignUpPane from "~/components/auth/SsoSignUpPane.vue"
import { api } from "~/lib/api/client"

// One card with three tabs; the tab lives in ?tab= so switching never remounts the card. /signup and
// /forgot-password redirect here, so links in emails and referral links (/signup?ref=…) keep working.
definePageMeta({ middleware: ["guest"], layout: "default" })

type Tab = "login" | "signup" | "forgot"
const tabs: { key: Tab; label: string; title: string; sub: string }[] = [
  { key: "login", label: "Đăng nhập", title: "Chào mừng trở lại", sub: "Đăng nhập để tiếp tục." },
  { key: "signup", label: "Tạo tài khoản", title: "Tạo tài khoản", sub: "Điền thông tin, xác nhận qua email là xong." },
  { key: "forgot", label: "Quên mật khẩu", title: "Quên mật khẩu", sub: "Nhận đường dẫn đặt mật khẩu mới qua email." },
]
const route = useRoute()
const router = useRouter()
const tab = computed<Tab>(() => (route.query.tab === "signup" ? "signup" : route.query.tab === "forgot" ? "forgot" : "login"))
const index = computed(() => tabs.findIndex((t) => t.key === tab.value))
// After Google/Microsoft vouched for a new email, the sign-up tab finishes that account instead.
const sso = computed(() => tab.value === "signup" && Boolean(route.query.sso))
const current = computed(() =>
  sso.value ? { ...tabs[1]!, title: "Hoàn tất tài khoản", sub: "Chỉ còn một bước." } : tabs[index.value]!)
const direction = ref(1)
const carryEmail = ref(String(route.query.email || ""))
function select(next: Tab, email?: string) {
  if (next === tab.value) return
  direction.value = tabs.findIndex((t) => t.key === next) > index.value ? 1 : -1
  if (email !== undefined) carryEmail.value = email
  const query: Record<string, string> = next === "login" ? {} : { tab: next }
  if (next === "signup" && route.query.ref) query.ref = String(route.query.ref)
  router.replace({ query })
}

const signup = useQuery({
  queryKey: ["/api/v1/auth/signup"],
  queryFn: () => api<{ data: { enabled: boolean } }>("/api/v1/auth/signup"),
  staleTime: 60_000,
})
const reset = useQuery({
  queryKey: ["/api/v1/auth/password/forgot"],
  queryFn: () => api<{ data: { enabled: boolean } }>("/api/v1/auth/password/forgot"),
  staleTime: 60_000,
})
</script>
<template>
  <AuthShell>
    <div class="login__card login__card--tabs" :style="{ '--pane-from': `${direction * 18}px`, '--pane-to': `${direction * -18}px` }">
      <AuthLogo />
      <div class="login__tabs" role="tablist" aria-label="Tài khoản">
        <span class="login__tab-ink" :style="{ transform: `translateX(${index * 100}%)` }" aria-hidden="true" />
        <button v-for="t in tabs" :key="t.key" type="button" role="tab" :aria-selected="tab === t.key" @click="select(t.key)">{{ t.label }}</button>
      </div>
      <header class="login__head">
        <h1>{{ current.title }}</h1>
        <p>{{ current.sub }}</p>
      </header>
      <div class="login__panes">
        <Transition name="pane" mode="out-in">
          <SignInPane v-if="tab === 'login'" key="login" :email="carryEmail" :reset-enabled="Boolean(reset.data.value?.data.enabled)" @forgot="select('forgot', $event)" />
          <SsoSignUpPane v-else-if="sso" key="sso" @cancel="router.replace({ query: { tab: 'signup' } })" />
          <SignUpPane
            v-else-if="tab === 'signup'"
            key="signup"
            :enabled="Boolean(signup.data.value?.data.enabled)"
            :ref-code="String(route.query.ref || '')"
            @back="select('login')"
          />
          <ForgotPane v-else key="forgot" :email="carryEmail" :enabled="Boolean(reset.data.value?.data.enabled)" @back="select('login')" />
        </Transition>
      </div>
      <p class="login__legal"><NuxtLink to="/privacy">Chính sách bảo mật</NuxtLink> · <NuxtLink to="/terms">Điều khoản sử dụng</NuxtLink></p>
    </div>
  </AuthShell>
</template>
