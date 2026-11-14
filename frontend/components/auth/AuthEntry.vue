<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import AuthLogo from "~/components/auth/AuthLogo.vue"
import AuthShell from "~/components/auth/AuthShell.vue"
import ForgotPane from "~/components/auth/ForgotPane.vue"
import SignInPane from "~/components/auth/SignInPane.vue"
import SignUpPane from "~/components/auth/SignUpPane.vue"
import SsoSignUpPane from "~/components/auth/SsoSignUpPane.vue"
import { api } from "~/lib/api/client"
import { rememberRef, rememberedRef } from "~/lib/inviteRef"

// One card with three tabs; the tab lives in ?tab= so switching never remounts the card. /signup and
// /forgot-password redirect here, so links in emails and referral links (/signup?ref=…) keep working.
useHead({ link: [{ rel: "canonical", href: "https://app.3rdvn.io.vn/" }] })

type Tab = "login" | "signup" | "forgot"
const tabs: { key: Tab; label: string; title: string; sub: string }[] = [
  { key: "login", label: "Đăng nhập", title: "Chào mừng trở lại", sub: "Đăng nhập để tiếp tục." },
  { key: "signup", label: "Tạo tài khoản", title: "Tạo tài khoản", sub: "Điền thông tin, xác nhận qua email là xong." },
  { key: "forgot", label: "Quên mật khẩu", title: "Quên mật khẩu", sub: "Nhận đường dẫn đặt mật khẩu mới qua email." },
]
const route = useRoute()
const router = useRouter()
if (import.meta.client && route.query.ref) rememberRef(route.query.ref)
const refCode = import.meta.client ? String(route.query.ref || rememberedRef()) : ""
// Phones get the "VIP Aurora" sign-in (owner, 2026-10-24, canvas H_Login); the panes inside are the same.
const phone = usePhone()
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
  <div v-if="phone" class="au aul">
    <div class="au-glow" style="height: 420px" />
    <AuLogo class="aul__float" :width="104" :glow="26" />
    <div class="aul__brand"><b>3RDHub</b><span>Vietnam</span></div>
    <div class="aul__hero"><div class="aul__eyebrow">AFFILIATE · MEMBERS ONLY</div><h1>Kiếm nhiều hơn.<br /><span>Nhận sớm hơn.</span></h1></div>
    <section class="au-rise aul__card">
      <div class="aul__tabs" role="tablist" aria-label="Tài khoản">
        <button v-for="t in tabs" :key="t.key" type="button" role="tab" :aria-selected="tab === t.key" @click="select(t.key)">{{ t.label }}</button>
      </div>
      <SignInPane v-if="tab === 'login'" key="login" :email="carryEmail" :reset-enabled="Boolean(reset.data.value?.data.enabled)" @forgot="select('forgot', $event)" />
      <SsoSignUpPane v-else-if="sso" key="sso" @cancel="router.replace({ query: { tab: 'signup' } })" />
      <SignUpPane v-else-if="tab === 'signup'" key="signup" :enabled="Boolean(signup.data.value?.data.enabled)" :ref-code="refCode" @back="select('login')" />
      <ForgotPane v-else key="forgot" :email="carryEmail" :enabled="Boolean(reset.data.value?.data.enabled)" @back="select('login')" />
    </section>
    <p class="aul__legal">Tiếp tục nghĩa là bạn đồng ý <NuxtLink to="/terms">Điều khoản</NuxtLink> &amp; <NuxtLink to="/privacy">Chính sách bảo vệ dữ liệu cá nhân</NuxtLink></p>
    <AuSupport guest />
  </div>
  <AuthShell v-else>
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
            :ref-code="refCode"
            @back="select('login')"
          />
          <ForgotPane v-else key="forgot" :email="carryEmail" :enabled="Boolean(reset.data.value?.data.enabled)" @back="select('login')" />
        </Transition>
      </div>
      <p class="login__legal"><NuxtLink to="/privacy">Bảo vệ dữ liệu cá nhân</NuxtLink> · <NuxtLink to="/terms">Điều khoản sử dụng</NuxtLink></p>
    </div>
  </AuthShell>
</template>

<style>
/* Đăng nhập trên điện thoại, "VIP Aurora" (canvas H_Login). The sign-in parts keep their markup; this restyles them. */
.aul { padding: calc(28px + var(--sat, env(safe-area-inset-top, 0px))) 0 24px; }
.aul__float { position: absolute !important; right: 22px; top: calc(92px + var(--sat, env(safe-area-inset-top, 0px))); animation: au-float 5s ease-in-out infinite; }
.aul__brand { padding: 0 26px; }
.aul__brand b { font-size: 21px; font-weight: 600; letter-spacing: -.4px; }
.aul__brand span { margin-left: 7px; font-size: 11px; font-weight: 600; letter-spacing: .12em; text-transform: uppercase; color: var(--au-muted); }
.aul__hero { padding: 96px 26px 0; }
.aul__eyebrow { font-size: 11px; font-weight: 600; letter-spacing: .08em; color: var(--au-cyan); }
.aul__hero h1 { margin: 10px 0 0; font-size: 30px; line-height: 1.2; font-weight: 600; letter-spacing: -.035em; }
.aul__hero h1 span { color: #aeb9ff; }
.aul__card { display: flex; flex-direction: column; gap: 11px; margin: 30px 16px 0; padding: 18px 18px 16px; border-radius: 28px; background: var(--au-glass-bg); border: 1px solid var(--au-glass-line); box-shadow: var(--au-glass-shadow); }
.aul__tabs { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 4px; padding: 4px; border-radius: 14px; background: rgba(255, 255, 255, .05); }
.aul__tabs button { height: 34px; padding: 0 2px; border: 0; border-radius: 10px; background: transparent; color: var(--au-muted); font: inherit; font-size: 12px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; cursor: pointer; }
.aul__tabs button[aria-selected="true"] { background: rgba(255, 255, 255, .12); color: var(--au-text); }
.aul .login__pane { display: flex; flex-direction: column; gap: 11px; }
.aul .login__label { font-size: 12.5px; color: var(--au-muted); }
.aul .login__field { display: grid; gap: 6px; }
.aul .login__control { display: flex; align-items: center; gap: 8px; height: 52px; padding: 0 4px 0 14px; border-radius: 16px; border: 1px solid rgba(255, 255, 255, .14); background: rgba(255, 255, 255, .05); }
.aul .login__control input { flex: 1; min-width: 0; width: 0; height: 100%; border: 0 !important; background: transparent !important; outline: none; box-shadow: none !important; padding: 0 !important; font: inherit; font-size: 15px !important; color: var(--au-text) !important; }
.aul .login__control input::placeholder { color: var(--au-muted); }
.aul .login__icon { color: var(--au-muted); flex: none; }
.aul .login__eye { display: grid; place-items: center; width: 44px; height: 44px; border: 0; background: transparent; color: var(--au-muted); }
.aul .login__linkbtn, .aul .login__forgot { border: 0; background: none; padding: 0; color: var(--au-cyan); font: inherit; font-size: 13.5px; font-weight: 600; cursor: pointer; }
.aul .login__label--row { display: flex; align-items: center; justify-content: space-between; }
.aul .login__submit { position: relative; overflow: hidden; display: flex; align-items: center; justify-content: center; gap: 8px; height: 54px; border: 0; border-radius: 16px; background: #fff; box-shadow: 0 0 30px rgba(124, 92, 255, .55); color: #07060f; font: inherit; font-size: 16px; font-weight: 600; cursor: pointer; }
.aul .login__submit:disabled { opacity: .7; }
.aul .login__submit-shine { display: none; }
/* Google / Microsoft side by side under the form (owner, 2026-10-24: the icons were piled into one 34px column). */
.aul .login__social { display: flex; flex-wrap: wrap; gap: 10px; order: 9; }
.aul .login__social::before { content: "Hoặc đăng nhập bằng"; flex: 0 0 100%; display: flex; align-items: center; justify-content: center; color: var(--au-muted); font-size: 13px; }
.aul .login__or { display: none; }
.aul .login__sso { flex: 1 1 0; min-width: 0; width: auto; display: flex; align-items: center; justify-content: center; gap: 8px; height: 50px; border-radius: 16px; background: var(--au-glass-bg); border: 1px solid var(--au-glass-line); box-shadow: var(--au-glass-shadow); color: var(--au-text); font: inherit; font-size: 14px; font-weight: 600; cursor: pointer; }
.aul .login__sso-mark svg { width: 20px; height: 20px; display: block; }
.aul .login__alert { padding: 10px 12px; border-radius: 12px; background: rgba(255, 122, 138, .14); color: var(--au-red); font-size: 13px; }
.aul .login__alert--info { background: rgba(34, 211, 238, .12); color: #a5f3fc; }
.aul .login__err { font-size: 12.5px; color: var(--au-red); }
.aul .login__help { margin: 0; font-size: 13px; color: var(--au-soft); }
.aul .login__pane :is(input, select, textarea):not(.login__control input) { min-height: 48px; border-radius: 14px; border: 1px solid rgba(255, 255, 255, .14) !important; background: rgba(255, 255, 255, .05) !important; color: var(--au-text) !important; }
.aul__legal { margin: auto 0 0; padding: 18px 16px 0; text-align: center; font-size: 12px; color: var(--au-muted); }
.aul__legal a { color: var(--au-soft); }
</style>
