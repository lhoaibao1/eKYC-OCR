<script setup lang="ts">
import ZaloReminder from "~/components/layout/ZaloReminder.vue"
import PromoBanners from "~/components/layout/PromoBanners.vue"
import HubSearch from "~/components/layout/HubSearch.vue"
import InviteButton from "~/components/affiliate/InviteButton.vue"
import MobileTabBar from "~/components/layout/MobileTabBar.vue"
import MobileBackBar from "~/components/layout/MobileBackBar.vue"
import { Menu as MenuIcon, X as CloseIcon } from "lucide"
import type { NavGroup } from "~/lib/navigation"
import type { ResolvedEntry } from "~/composables/useNavLayout"
import SidebarNav from "~/components/layout/SidebarNav.vue"
import BreadcrumbBar from "~/components/layout/BreadcrumbBar.vue"
import NotificationMenu from "~/components/layout/NotificationMenu.vue"
import UserMenu from "~/components/layout/UserMenu.vue"
import { useAppearance } from "~/composables/useAppearance"

defineProps<{ groups: NavGroup[]; menu?: ResolvedEntry[]; staging?: string }>()
const mobileOpen = ref(false)
const collapsed = ref(false)
const route = useRoute()
watch(() => route.fullPath, () => {
  mobileOpen.value = false
})
onMounted(() => {
  collapsed.value = localStorage.getItem("3rd_sidebar_collapsed") === "1"
})
function toggleSide() {
  collapsed.value = !collapsed.value
  localStorage.setItem("3rd_sidebar_collapsed", collapsed.value ? "1" : "0")
}
const look = useAppearance()
const brand = computed(() => look.data.value?.data.product_name || "3RDHub Vietnam")
const year = new Date().getFullYear()
</script>

<template>
  <div class="hub-astra">
    <div class="nova-shell" :class="{ 'nova-shell--collapsed': collapsed }">
      <div class="nova-backdrop" :class="{ 'nova-backdrop--visible': mobileOpen }" @click="mobileOpen = false" />
      <SidebarNav :groups="groups" :menu="menu" plane="tenant" :collapsed="collapsed" :open="mobileOpen" @navigate="mobileOpen = false" @toggle-collapse="toggleSide" />
      <div class="nova-main">
        <header class="app-topbar">
          <div class="app-header">
            <div class="app-header__inner nova-app-header__inner">
              <div class="app-header__start">
                <button type="button" class="app-header__menu-btn" :aria-label="mobileOpen ? 'Đóng menu' : 'Mở menu'" :aria-expanded="mobileOpen" aria-controls="hub-sidebar" @click="mobileOpen = !mobileOpen">
                  <AnimatedIcon :icon="mobileOpen ? CloseIcon : MenuIcon" :size="18" />
                </button>
                <BreadcrumbBar plane="tenant" />
              </div>
              <div class="app-header__actions">
                <Badge v-if="staging" tone="warning">{{ staging }}</Badge>
                <InviteButton />
                <HubSearch />
                <NotificationMenu />
                <UserMenu />
              </div>
            </div>
          </div>
        </header>
        <MobileBackBar />
        <main class="nova-content">
          <ZaloReminder />
          <PromoBanners />
          <slot />
        </main>
        <MobileTabBar />
        <footer class="app-footer">
          <span>© {{ year }} {{ brand }}. Mọi quyền được bảo lưu.</span>
          <nav aria-label="Liên kết chân trang">
            <NuxtLink to="/privacy">Bảo vệ dữ liệu cá nhân</NuxtLink>
            <NuxtLink to="/terms">Điều khoản sử dụng</NuxtLink>
          </nav>
        </footer>
      </div>
    </div>
  </div>
</template>

<style scoped>
</style>
<style>
/* Footer under every app page; the main column is a flex column so it sits at the bottom of short pages. */
html .hub-astra .nova-main { display: flex !important; flex-direction: column !important; min-height: 100vh; }
html .hub-astra .nova-content { flex: 1 0 auto; }
.app-footer {
  /* Pinned to the bottom of the screen, no frame: same colour as the page, small text. */
  position: sticky; bottom: 0; z-index: 5;
  display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 4px 16px; padding: 6px clamp(16px, 3vw, 36px);
  font-size: .74rem; color: var(--hub-muted, var(--color-body-subtle, #71717a));
  background: var(--hub-bg, var(--color-background, #f6f4fb));
}
.app-footer nav { display: flex; gap: 14px; }
.app-footer a { color: inherit; text-decoration: none; transition: color .15s ease; }
.app-footer a:hover { color: var(--hub-accent, var(--color-brand)); }
</style>
