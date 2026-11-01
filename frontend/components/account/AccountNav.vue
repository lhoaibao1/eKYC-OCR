<script setup lang="ts">
const route = useRoute()
const tenant = useTenantStore()
// Only TeamLead and AM bring people in; Publisher, DSA, TSA have no team, so no referral page.
const all = [
  { label: "Thông tin cá nhân", to: "/account" },
  { label: "Thanh toán", to: "/account/payment" },
  { label: "Định danh", to: "/account/identity" },
  { label: "Hợp đồng", to: "/account/contract" },
  { label: "Mật khẩu", to: "/account/password" },
  { label: "Đăng nhập liên kết", to: "/account/sign-in" },
  { label: "Mời CTV", to: "/account/referral" },
  { label: "Giao diện", to: "/account/appearance" },
  { label: "Thông báo Zalo", to: "/account/zalo" },
]
const contract = useContractOn()
const items = computed(() => all.filter((i) => (i.to !== "/account/referral" || tenant.context?.can_refer) && (i.to !== "/account/contract" || contract.on.value)))
function on(path: string) {
  return route.path === path
}
</script>
<template>
  <nav class="account-nav" aria-label="Tài khoản">
    <NuxtLink v-for="item in items" :key="item.to" :to="item.to" :class="{ 'account-nav__on': on(item.to) }">{{ item.label }}</NuxtLink>
  </nav>
</template>
<style scoped>
.account-nav { display: flex; flex-wrap: wrap; gap: 8px; }
.account-nav a { padding: 6px 10px; border-radius: 999px; border: 1px solid var(--color-border-default); color: inherit; text-decoration: none; font-size: 13px; }
.account-nav__on { background: var(--color-brand); color: #fff !important; border-color: transparent; }
</style>
<style>
/* Phones move between account pages from the "Tôi" tab and the back button. */
@media (max-width: 767px) { .account-nav { display: none !important; } }
</style>
