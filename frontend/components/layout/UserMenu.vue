<script setup lang="ts">
import { LogOut } from "lucide-vue-next"
import { Moon, Sun } from "lucide"
import { queryClient } from "~/lib/query/client"
import { api } from "~/lib/api/client"
import { applyAppearance, effectiveAppearance, saveUIPref, useAppearance } from "~/composables/useAppearance"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

const session = useSessionStore()
const tenant = useTenantStore()
const look = useAppearance()
const busy = ref(false)
const modeBusy = ref(false)
const mode = computed(() => (look.data.value?.data ? effectiveAppearance(look.data.value.data).color_mode : session.uiPref.color_mode) || "dark")
const iconMode = ref(mode.value)
let modeReveal: Promise<void> | undefined
watch(mode, async (_next, _previous, onCleanup) => {
  let cancelled = false
  onCleanup(() => { cancelled = true })
  // View Transitions freeze the page into snapshots. Morph the live icon once
  // the circular reveal finishes, so its motion is actually visible.
  await modeReveal
  if (!cancelled) iconMode.value = mode.value
})
const name = computed(() => session.user?.display_name || "Tài khoản")
const email = computed(() => session.user?.email || "")
const role = computed(() => tenant.context?.role_name || "")
const items = [
  { label: "Thông tin cá nhân", to: "/account" },
  { label: "Thông tin thanh toán", to: "/account/payment" },
  { label: "Thông tin định danh", to: "/account/identity" },
  { label: "Hợp đồng điện tử", to: "/account/contract" },
  { label: "Đổi mật khẩu", to: "/account/password" },
  { label: "API key cá nhân", to: "/account/api-key" },
  { label: "Giao diện của tôi", to: "/account/appearance" },
  { label: "Thông báo Zalo", to: "/account/zalo" },
]

// Light/dark switches at once — the new look spreads in a circle from the button (View Transitions) — and is
// saved in the background; a failed save puts the old look back.
async function toggleMode(event: MouseEvent) {
  if (modeBusy.value) return
  modeBusy.value = true
  // Light/dark is each person's own choice (saved for them only, no permission needed).
  const unit = look.data.value?.data
  const next = mode.value === "dark" ? "light" : "dark"
  const previous = { ...session.uiPref }
  const show = (pref: { ui_system: string; color_mode: string }) => {
    session.uiPref = pref
    applyAppearance(unit)
  }
  const target = { ...previous, color_mode: next }
  const doc = document as Document & { startViewTransition?: (cb: () => unknown) => { ready: Promise<void>; finished: Promise<void> } }
  const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches
  if (doc.startViewTransition && !still) {
    const x = event.clientX || window.innerWidth - 40
    const y = event.clientY || 40
    const r = Math.hypot(Math.max(x, window.innerWidth - x), Math.max(y, window.innerHeight - y))
    const transition = doc.startViewTransition(async () => {
      show(target)
      await nextTick()
    })
    modeReveal = transition.finished.catch(() => {})
    transition.ready
      .then(() =>
        document.documentElement.animate(
          { clipPath: [`circle(0px at ${x}px ${y}px)`, `circle(${r}px at ${x}px ${y}px)`] },
          { duration: 650, easing: "cubic-bezier(.4, 0, .2, 1)", pseudoElement: "::view-transition-new(root)" },
        ),
      )
      .catch(() => {})
  } else {
    show(target)
  }
  try {
    await saveUIPref({ color_mode: next })
  } catch (err) {
    show(previous)
    toast({ tone: "error", title: errorMessage(err, "Không đổi được chế độ sáng/tối") })
  } finally {
    modeBusy.value = false
  }
}

// Sign-out: straight to the sign-in page, no animation or wait (owner, 2026-10-07).
async function logout() {
  busy.value = true
  try {
    await api("/api/v1/auth/logout", { method: "POST" })
  } catch {
    // The session is cleared locally even if the server is already expired.
  }
  session.reset()
  tenant.reset()
  queryClient.clear()
  await navigateTo("/auth/login")
}
</script>
<template>
  <DropdownMenu>
    <DropdownMenuTrigger>
      <Button variant="ghost" type="button" class="hub-press h-auto max-w-[16rem] px-2 py-1" aria-label="Tài khoản">
        <UserAvatar :src="session.user?.avatar_url" :name="session.user?.display_name || session.user?.email" :size="36" />
        <span class="hidden min-w-0 text-left sm:block">
          <span class="block truncate text-sm font-semibold leading-tight">{{ name }}</span>
          <span v-if="role" class="account-role block truncate text-xs leading-tight">{{ role }}</span>
        </span>
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent>
      <div class="flex items-center justify-between gap-3 px-2 py-1">
        <div class="min-w-0">
          <DropdownMenuLabel class="px-0">{{ name }}</DropdownMenuLabel>
          <p class="truncate text-xs text-muted">{{ email }}</p>
          <p v-if="role" class="truncate text-xs text-muted">{{ role }}</p>
        </div>
        <button type="button" class="account-mode" :disabled="modeBusy" :aria-label="mode === 'dark' ? 'Đang tối' : 'Đang sáng'" @click.stop="toggleMode($event)">
          <AnimatedIcon :icon="iconMode === 'dark' ? Moon : Sun" :size="16" />
        </button>
      </div>
      <DropdownMenuSeparator />
      <DropdownMenuItem v-for="item in items" :key="item.to" @click="navigateTo(item.to)">
        {{ item.label }}
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuItem :disabled="busy" @click="logout">
        <LogOut :size="16" /> Đăng xuất
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
<style scoped>
.account-mode { display: grid; place-items: center; width: 32px; height: 32px; flex-shrink: 0; border-radius: 999px; border: 1px solid var(--color-border-default); background: var(--color-brand); color: #fff; cursor: pointer; }
.account-role { margin-top: 2px; color: var(--hub-muted, var(--color-body-subtle)); font-weight: 500; }
</style>
