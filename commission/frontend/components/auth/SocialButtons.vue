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
