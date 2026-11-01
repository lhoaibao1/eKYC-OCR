<script setup lang="ts">
import { ZALO_SUPPORT_GROUP } from "~/lib/support"
import ZaloIcon from "~/components/ui/ZaloIcon.vue"
import { useQuery } from "@tanstack/vue-query"
import { BadgeCheck, Bell, ChevronRight, FileSignature, KeyRound, Landmark, Link2, LogOut, Moon, Palette, Share2, ShieldCheck, Sun, UserRound } from "lucide-vue-next"
import type { Component } from "vue"
import { api } from "~/lib/api/client"
import { applyAppearance, effectiveAppearance, saveUIPref, useAppearance } from "~/composables/useAppearance"
import { useAccount } from "~/composables/useAccount"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Tab "Tôi" on a phone (owner, 2026-10-09): who I am, what is still missing before I can be paid (identity, bank
// account, contract), my settings as a list, light/dark, sign out. Each row opens the existing account page.
const session = useSessionStore()
const tenant = useTenantStore()
const look = useAppearance()
const { form, load } = useAccount()
onMounted(() => load().catch(() => {}))
// The service agreement (pages/account/contract.vue); members without a member record get no row state.
const contract = useContractOn()
const kyc = useQuery({ queryKey: ["/api/v1/tenant/account/kyc"], queryFn: () => api<{ data: { status: string } }>("/api/v1/tenant/account/kyc") })

const name = computed(() => session.user?.display_name || session.user?.email || "")
const me = computed(() => tenant.context?.me)
const roleShort: Record<string, string> = { admin: "ADMIN", sale_admin: "SA", hod: "HOD", am: "AM", team_lead: "TL", publisher: "PUB", dsa: "DSA", tsa: "TSA", advertiser: "ADV" }
const badge = computed(() => roleShort[tenant.context?.role_code ?? ""] ?? "")
const line = computed(() => {
  const m = me.value
  if (!m) return ""
  return [m.team_lead_name && `TL: ${m.team_lead_name}`, m.am_name && `AM: ${m.am_name}`, m.team_size > 0 && `Quản lý ${m.team_size} người`].filter(Boolean).join(" · ")
})

type Check = { to: string; label: string; icon: Component; ok: boolean | null; text: string }
const checks = computed<Check[]>(() => {
  const k = kyc.data.value?.data.status
  const bank = Boolean(form.bank_account_number)
  return [
    { to: "/account/identity", label: "Định danh", icon: BadgeCheck, ok: k === "approved" || k === "exempt" ? true : k ? false : null, text: k === "approved" || k === "exempt" ? "Đã duyệt" : k === "pending" ? "Đang chờ duyệt" : k === "rejected" ? "Bị trả lại, làm lại" : k ? "Chưa định danh" : "" },
    { to: "/account/payment", label: "Tài khoản nhận tiền", icon: Landmark, ok: bank, text: bank ? [form.bank_name, form.bank_account_number].filter(Boolean).join(" · ") : "Chưa có" },
    ...(contract.on.value ? [{ to: "/account/contract", label: "Hợp đồng", icon: FileSignature, ok: contract.signed.value, text: ({ requested: "Chờ bạn ký · ký để rút tiền", signed: "Đã ký · chờ công ty duyệt", approved: "Đã duyệt", void: "Đã hủy", cancelled: "Đã hủy yêu cầu" } as Record<string, string>)[contract.status.value] ?? "" }] : []),
  ]
})

const menu = computed(() => [
  { to: "/account?edit=1", label: "Thông tin cá nhân", icon: UserRound },
  { to: "/notifications", label: "Thông báo", icon: Bell },
  { to: "/account/zalo", label: "Thông báo Zalo", icon: Bell },
  { to: ZALO_SUPPORT_GROUP, label: "Nhóm hỗ trợ Zalo", icon: ZaloIcon },
  ...(tenant.context?.can_refer ? [{ to: "/account/referral", label: "Mời CTV", icon: Share2 }] : []),
  { to: "/account/password", label: "Đổi mật khẩu", icon: KeyRound },
  { to: "/account/sign-in", label: "Đăng nhập Google / Microsoft", icon: Link2 },
  { to: "/setting/security", label: "Bảo mật 2 lớp", icon: ShieldCheck },
  { to: "/account/appearance", label: "Giao diện", icon: Palette },
])

const mode = computed(() => (look.data.value?.data ? effectiveAppearance(look.data.value.data).color_mode : session.uiPref.color_mode) || "dark")
async function toggleMode() {
  const next = mode.value === "dark" ? "light" : "dark"
  const previous = { ...session.uiPref }
  session.uiPref = { ...previous, color_mode: next }
  applyAppearance(look.data.value?.data)
  try {
    await saveUIPref({ color_mode: next })
  } catch (err) {
    session.uiPref = previous
    applyAppearance(look.data.value?.data)
    toast({ tone: "error", title: errorMessage(err, "Không đổi được chế độ sáng/tối") })
  }
}

// Sign-out: straight to the sign-in page, no app reload (composables/useSignOut).
const { signOut: logout, busy: signingOut } = useSignOut()
</script>

<template>
  <div class="mx-page me">
    <section class="me__card">
      <span class="me__avatar"><UserAvatar :src="session.user?.avatar_url" :name="name" :size="72" /><b v-if="badge">{{ badge }}</b></span>
      <strong class="me__name">{{ name }}</strong>
      <span class="me__sub">{{ [me?.rd_code, tenant.context?.role_name].filter(Boolean).join(" · ") }}</span>
      <span v-if="line" class="me__line">{{ line }}</span>
      <span class="me__mail">{{ session.user?.email }}</span>
    </section>
    <div class="mx-body">

    <section class="me__group">
      <h2>Để nhận hoa hồng</h2>
      <NuxtLink v-for="c in checks" :key="c.to" :to="c.to" class="me__row">
        <span class="me__icon"><component :is="c.icon" :size="20" /></span>
        <span class="me__text"><b>{{ c.label }}</b><small :class="{ 'me__ok': c.ok === true, 'me__warn': c.ok === false }">{{ c.text }}</small></span>
        <ChevronRight :size="18" class="me__chev" />
      </NuxtLink>
    </section>

    <section class="me__group">
      <h2>Tài khoản</h2>
      <NuxtLink v-for="m in menu" :key="m.to" :to="m.to" class="me__row" :target="m.to.startsWith('http') ? '_blank' : undefined">
        <span class="me__icon"><component :is="m.icon" :size="20" /></span>
        <span class="me__text"><b>{{ m.label }}</b></span>
        <ChevronRight :size="18" class="me__chev" />
      </NuxtLink>
      <button type="button" class="me__row" @click="toggleMode">
        <span class="me__icon"><component :is="mode === 'dark' ? Moon : Sun" :size="20" /></span>
        <span class="me__text"><b>Chế độ tối</b></span>
        <span class="me__switch" :class="{ 'me__switch--on': mode === 'dark' }" role="switch" :aria-checked="mode === 'dark'"><i /></span>
      </button>
    </section>

    <button type="button" class="me__logout" @click="logout"><LogOut :size="18" /> Đăng xuất</button>
    </div>
  </div>
</template>

<style scoped>
.me { gap: 0; }
.me__card { padding-top: calc(28px + var(--sat, 0px)) !important; border-radius: 0 0 32px 32px !important; display: grid; justify-items: center; gap: 4px; padding: 22px 16px 18px; border-radius: 22px; color: #fff; text-align: center; background: var(--mx-grad); box-shadow: 0 14px 30px rgba(162, 75, 255, .3); }
.me__avatar { position: relative; display: block; width: 72px; height: 72px; border-radius: 50%; box-shadow: 0 0 0 3px rgba(255, 255, 255, .5); margin-bottom: 6px; }
.me__avatar b { position: absolute; right: -10px; bottom: -4px; padding: 1px 7px; border-radius: 999px; font-size: 11px; font-weight: 800; background: #fff; color: var(--hub-accent, #1557d4); }
.me__name { font-size: 19px; color: #fff; }
.me__sub { font-size: 13px; color: rgba(255, 255, 255, .85); }
.me__line { font-size: 13px; font-weight: 600; color: #fff; }
.me__mail { font-size: 12.5px; color: rgba(255, 255, 255, .75); }
.me__group { display: grid; border-radius: 24px; overflow: hidden; background: var(--mx-card); box-shadow: var(--mx-shadow); }
.me__group h2 { margin: 0; padding: 12px 16px 6px; font-size: 12.5px; font-weight: 700; text-transform: uppercase; letter-spacing: .03em; color: var(--hub-muted, var(--color-body-subtle)); }
.me__row { display: flex; align-items: center; gap: 12px; width: 100%; min-height: 56px; padding: 8px 12px 8px 16px; border: 0; border-top: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; text-align: left; font: inherit; color: inherit; text-decoration: none; cursor: pointer; }
.me__icon { flex-shrink: 0; width: 36px; height: 36px; border-radius: 11px; display: grid; place-items: center; color: var(--hub-accent, #1557d4); background: color-mix(in srgb, var(--hub-accent, #1557d4) 12%, transparent); }
.me__text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.me__text b { font-size: 15px; font-weight: 600; color: var(--hub-text, var(--color-heading)); }
.me__text small { font-size: 12.5px; color: var(--hub-muted, var(--color-body-subtle)); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.me__text small.me__ok { color: #16a34a; }
.me__text small.me__warn { color: #d97706; font-weight: 600; }
.me__chev { flex-shrink: 0; color: var(--hub-muted, var(--color-body-subtle)); }
.me__switch { flex-shrink: 0; position: relative; width: 48px; height: 28px; border-radius: 999px; background: var(--hub-line, #d4d4d8); transition: background-color .2s ease; }
.me__switch i { position: absolute; top: 3px; left: 3px; width: 22px; height: 22px; border-radius: 50%; background: #fff; box-shadow: 0 1px 3px rgba(0, 0, 0, .25); transition: transform .2s ease; }
.me__switch--on { background: var(--hub-accent, #1557d4); }
.me__switch--on i { transform: translateX(20px); }
.me__logout { display: inline-flex; align-items: center; justify-content: center; gap: 8px; min-height: 52px; border-radius: 16px; border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-card, var(--color-neutral-primary)); color: #dc2626; font: inherit; font-weight: 700; font-size: 15px; cursor: pointer; }
</style>
