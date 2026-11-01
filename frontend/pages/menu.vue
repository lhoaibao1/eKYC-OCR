<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Bell, ChevronRight, CircleHelp, FileText, Landmark, LogOut, Percent, Share2, UserRound, Wallet } from "lucide-vue-next"
import type { Component } from "vue"
import { api } from "~/lib/api/client"
import { useNavLayout } from "~/composables/useNavLayout"
import { ZALO_SUPPORT_GROUP } from "~/lib/support"
import { personInitials } from "~/lib/mx"
import { vnd } from "~/lib/aurora"

// Tôi, "VIP Aurora" (owner, 2026-10-24, canvas H_Profile): who I am with my referral code, my wallet with Rút tiền,
// my account pages, then every other page this person may open (grouped like the menu) so nothing the app could do
// before is lost, sign out and the app's version. Phone tab "Tôi".
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type Tool = { to: string; label: string; icon: Component }
const { visibility, tenant, can } = useAccess()
const session = useSessionStore()
const layout = useNavLayout()
const name = computed(() => session.user?.display_name || session.user?.email || "")
const rd = computed(() => tenant.context?.me?.rd_code || "")
const role = computed(() => tenant.context?.role_name || "")
// Phiên bản on a phone: the owner's notes for phones (useReleases "mobile") and the earlier ones.
const { of: releaseOf } = useReleases()
const release = computed(() => releaseOf("mobile"))
const history = computed(() => release.value?.history ?? [])
const { build } = useAppUpdate()
const showHistory = ref(false)
const day = (iso?: string) => (iso ? iso.split("-").reverse().join("/") : "")

type WalletData = { member: boolean; balance?: { available: number }; bank?: { bank_name: string; bank_account_number: string } }
const wallet = useQuery({ queryKey: ["/api/v1/wallet"], queryFn: () => api<{ data: WalletData }>("/api/v1/wallet"), enabled: computed(() => can("wallet.withdraw")) })
const w = computed(() => wallet.data.value?.data)
const bankTail = computed(() => (w.value?.bank?.bank_account_number ? `${w.value.bank.bank_name || ""} ••• ${w.value.bank.bank_account_number.slice(-4)}`.trim() : ""))

const contract = useContractOn()
const mine = computed(() => [
  { to: "/account", label: "Thông tin cá nhân", icon: UserRound, end: "" },
  { to: "/account/payment", label: "Tài khoản nhận tiền & thuế", icon: Landmark, end: bankTail.value },
  ...(contract.on.value ? [{ to: "/account/contract", label: "Hợp đồng", icon: FileText, end: "" }] : []),
  ...(can("conversions.read") ? [{ to: "/payment/commission/pricing", label: "Khoán hoa hồng", icon: Percent, end: "" }] : []),
  // Link mời CTV for a TeamLead / AM (owner, 2026-10-28).
  ...(useTenantStore().context?.can_refer ? [{ to: "/account/referral", label: "Mời CTV", icon: Share2, end: "" }] : []),
  { to: "/notifications", label: "Thông báo", icon: Bell, end: "" },
])
// Everything else the menu gives this person (the pages above and the bar's tabs are not repeated).
const covered = new Set(["/dashboard", "/campaigns", "/report/orders", "/user_manager/members", "/menu", "/account", "/account/payment", "/account/contract", "/payment/commission/pricing", "/notifications", "/payment/wallet"])
const more = computed(() => {
  const out: Tool[] = []
  for (const entry of layout.menu.value) {
    const items = entry.type === "link" ? [entry.item] : entry.items
    for (const it of items) if (visibility(it) !== "hide" && !covered.has(it.to) && !out.some((t) => t.to === it.to)) out.push({ to: it.to, label: it.label, icon: it.icon })
  }
  return out
})

// Sign-out: straight to the sign-in page, no app reload (composables/useSignOut).
const { signOut: logout, busy: signingOut } = useSignOut()
</script>

<template>
  <div class="au me2">
    <div class="au-glow" style="height: 300px" />
    <div class="au-body me2__body">
      <div class="me2__who">
        <span class="au-ini au-ini--round me2__av"><img v-if="session.user?.avatar_url" :src="session.user.avatar_url" alt="" /><template v-else>{{ personInitials(name) }}</template></span>
        <div class="me2__id">
          <b>{{ name }}</b>
          <span v-if="rd" class="au-muted">Mã giới thiệu <b class="me2__rd">{{ rd }}</b></span>
          <span v-if="role" class="au-muted me2__role">{{ role }}</span>
        </div>
      </div>

      <NuxtLink v-if="w?.member" to="/payment/wallet" class="au-glass me2__wallet">
        <span class="au-ico" style="width: 44px; height: 44px; border-radius: 14px"><Wallet :size="22" /></span>
        <div><span class="au-muted">Ví hoa hồng</span><b class="au-num">{{ vnd(w.balance?.available) }}</b></div>
        <span class="me2__pill">Rút tiền</span>
      </NuxtLink>

      <div class="au-list">
        <NuxtLink v-for="m in mine" :key="m.to" :to="m.to" class="au-row"><span class="au-row__ico"><component :is="m.icon" :size="18" /></span><span class="au-row__main"><span>{{ m.label }}</span></span><small v-if="m.end" class="au-muted">{{ m.end }}</small><ChevronRight :size="18" class="au-row__chev" /></NuxtLink>
        <a :href="ZALO_SUPPORT_GROUP" target="_blank" rel="noopener" class="au-row"><span class="au-row__ico"><CircleHelp :size="18" /></span><span class="au-row__main"><span>Trung tâm trợ giúp</span></span><ChevronRight :size="18" class="au-row__chev" /></a>
      </div>

      <template v-if="more.length">
        <div class="au-h2"><h2>Chức năng khác</h2></div>
        <div class="au-list">
          <NuxtLink v-for="t in more" :key="t.to" :to="t.to" class="au-row"><span class="au-row__ico"><component :is="t.icon" :size="18" /></span><span class="au-row__main"><span>{{ t.label }}</span></span><ChevronRight :size="18" class="au-row__chev" /></NuxtLink>
        </div>
      </template>

      <button type="button" class="au-btn au-btn--danger me2__out" :disabled="signingOut" @click="logout"><LogOut :size="18" />Đăng xuất</button>

      <section v-if="release" class="au-card me2__ver" aria-label="Phiên bản">
        <div class="me2__verhead"><AuLogo :width="34" /><b>3RDHub Vietnam</b><span>Phiên bản {{ release.version }}</span></div>
        <small class="au-muted">Phát hành {{ day(release.date) }} · bản dựng {{ build.slice(0, 8) }}</small>
        <ul v-if="release.notes.length"><li v-for="n in release.notes" :key="n">{{ n }}</li></ul>
        <button v-if="history.length" type="button" class="me2__histbtn" @click="showHistory = !showHistory">{{ showHistory ? "Ẩn các phiên bản trước" : `Các phiên bản trước (${history.length})` }}</button>
        <div v-if="showHistory" class="me2__hist">
          <div v-for="h in history" :key="h.version">
            <b>Phiên bản {{ h.version }}</b><small class="au-muted"> · {{ day(h.date) }}</small>
            <ul><li v-for="n in h.notes" :key="n">{{ n }}</li></ul>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.me2__body { padding-top: calc(18px + var(--sat, env(safe-area-inset-top, 0px))); }
.me2__who { display: flex; align-items: center; gap: 14px; padding: 10px 2px 4px; }
.me2__av { width: 64px; height: 64px; font-size: 22px; font-weight: 600; overflow: hidden; }
.me2__av img { width: 100%; height: 100%; object-fit: cover; }
.me2__id { display: grid; gap: 6px; min-width: 0; }
.me2__id > b { font-size: 20px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.me2__id > span { font-size: 13px; }
.me2__rd { margin-left: 6px; padding: 2px 10px; border-radius: 99px; background: rgba(255, 255, 255, .12); color: var(--au-text); font-weight: 600; }
.me2__role { margin-top: -2px; }
.me2__wallet { display: flex; align-items: center; gap: 12px; padding: 14px; border-radius: 20px; text-decoration: none; color: var(--au-text); }
.me2__wallet > div { display: grid; flex: 1; min-width: 0; }
.me2__wallet > div span { font-size: 12px; }
.me2__wallet > div b { font-size: 18px; font-weight: 600; }
.me2__pill { padding: 8px 14px; border-radius: 99px; background: #fff; color: #07060f; font-size: 13px; font-weight: 600; }
.au-row__main span { font-size: 14.5px; }
.me2__out { width: 100%; height: 50px; }
.me2__ver { display: grid; gap: 6px; }
.me2__histbtn { justify-self: start; padding: 4px 0; border: 0; background: none; color: var(--au-cyan); font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.me2__hist { display: grid; gap: 12px; padding-top: 8px; border-top: 1px solid var(--au-sep); }
.me2__hist b { font-size: 13.5px; font-weight: 600; }
.me2__verhead { display: flex; align-items: center; gap: 10px; }
.me2__verhead b { font-size: 14px; font-weight: 600; }
.me2__verhead span { margin-left: auto; padding: 2px 10px; border-radius: 99px; font-size: 12px; font-weight: 600; color: #07060f; background: var(--au-grad); }
.me2__ver small { font-size: 12px; }
.me2__ver ul { margin: 4px 0 0; padding-left: 18px; display: grid; gap: 4px; font-size: 13px; color: var(--au-soft); }
</style>
