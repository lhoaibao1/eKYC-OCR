<script setup lang="ts">
import ZaloReminder from "~/components/layout/ZaloReminder.vue"
import { Search, X } from "lucide-vue-next"
import { Menu as MenuIcon, X as CloseIcon } from "lucide"
import type { NavGroup } from "~/lib/navigation"
import type { ResolvedEntry } from "~/composables/useNavLayout"
import SidebarNav from "~/components/layout/SidebarNav.vue"
import BreadcrumbBar from "~/components/layout/BreadcrumbBar.vue"
import NotificationMenu from "~/components/layout/NotificationMenu.vue"
import UserMenu from "~/components/layout/UserMenu.vue"
import { api } from "~/lib/api/client"
import { useAppearance } from "~/composables/useAppearance"

defineProps<{ groups: NavGroup[]; menu?: ResolvedEntry[]; staging?: string }>()
const mobileOpen = ref(false)
const collapsed = ref(false)
const route = useRoute()
const searchOpen = ref(false)
const searchText = ref("")
const searchHits = ref<{ kind: string; id: string; label: string; href: string }[]>([])
let searchTimer = 0
watch(() => route.fullPath, () => {
  mobileOpen.value = false
  searchOpen.value = false
})
onMounted(() => {
  collapsed.value = localStorage.getItem("3rd_sidebar_collapsed") === "1"
})
function toggleSide() {
  collapsed.value = !collapsed.value
  localStorage.setItem("3rd_sidebar_collapsed", collapsed.value ? "1" : "0")
}
const searchInput = ref<HTMLInputElement | null>(null)
function openSearch() {
  searchOpen.value = true
  nextTick(() => searchInput.value?.focus())
}
function closeSearch() {
  searchOpen.value = false
  searchText.value = ""
  searchHits.value = []
}
watch(searchText, (value) => {
  window.clearTimeout(searchTimer)
  if (value.trim().length < 2) {
    searchHits.value = []
    return
  }
  searchTimer = window.setTimeout(async () => {
    try {
      const res = await api<{ data: { kind: string; id: string; label: string; href: string }[] }>(`/api/v1/search?q=${encodeURIComponent(value.trim())}`)
      searchHits.value = res.data || []
    } catch {
      searchHits.value = []
    }
  }, 200)
})
const look = useAppearance()
const brand = computed(() => look.data.value?.data.product_name || "3RDVN HUB")
const year = new Date().getFullYear()
function kindLabel(kind: string) {
  if (kind === "publisher") return "Thành viên"
  if (kind === "advertiser") return "Advertiser"
  return "Chiến dịch"
}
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
                <div class="top-search" :class="{ 'top-search--open': searchOpen }">
                  <button type="button" class="top-search__btn hub-press" aria-label="Tìm kiếm" @click="openSearch">
                    <Search :size="16" />
                  </button>
                  <input ref="searchInput" v-model="searchText" class="top-search__input" type="search" placeholder="Tìm chiến dịch, thành viên..." :tabindex="searchOpen ? 0 : -1" :aria-hidden="!searchOpen" @keydown.esc="closeSearch" />
                  <button type="button" class="top-search__close" aria-label="Đóng tìm kiếm" :tabindex="searchOpen ? 0 : -1" @click="closeSearch"><X :size="14" /></button>
                  <Transition name="hub-fade">
                    <div v-if="searchOpen && searchHits.length" class="top-search__hits">
                      <NuxtLink v-for="hit in searchHits" :key="hit.kind + hit.id" :to="hit.href" @click="closeSearch">
                        <small>{{ kindLabel(hit.kind) }}</small>
                        {{ hit.label }}
                      </NuxtLink>
                    </div>
                  </Transition>
                </div>
                <NotificationMenu />
                <UserMenu />
              </div>
            </div>
          </div>
        </header>
        <main class="nova-content">
          <ZaloReminder />
          <slot />
        </main>
        <footer class="app-footer">
          <span>© {{ year }} {{ brand }}. Mọi quyền được bảo lưu.</span>
          <nav aria-label="Liên kết chân trang">
            <NuxtLink to="/privacy">Chính sách bảo mật</NuxtLink>
            <NuxtLink to="/terms">Điều khoản sử dụng</NuxtLink>
          </nav>
        </footer>
      </div>
    </div>
  </div>
</template>

<style scoped>
.top-search { position: relative; display: inline-flex; align-items: center; height: 36px; padding: 0 2px; border: 1px solid transparent; border-radius: 999px; transition: background-color .22s ease, border-color .22s ease, box-shadow .22s ease; }
.top-search__btn, .top-search__close { display: grid; place-items: center; flex-shrink: 0; width: 32px; height: 32px; border: 0; border-radius: 999px; background: transparent; color: inherit; cursor: pointer; }
.top-search__btn:hover, .top-search__close:hover { background: var(--color-neutral-primary-strong, rgba(0, 0, 0, .05)); }
.top-search .top-search__input { width: 0; min-width: 0; height: 30px; padding: 0 !important; border: 0 !important; border-radius: 0 !important; background: transparent !important; box-shadow: none !important; color: inherit; outline: none; opacity: 0; transition: width .28s cubic-bezier(.4, 0, .2, 1), opacity .2s ease, padding .28s ease; }
.top-search__close { width: 0; opacity: 0; overflow: hidden; pointer-events: none; transition: width .28s cubic-bezier(.4, 0, .2, 1), opacity .2s ease; }
.top-search--open { border-color: var(--color-border-default); background: var(--color-neutral-primary); box-shadow: 0 4px 14px rgba(0, 0, 0, .06); }
.top-search--open .top-search__input { width: 220px; padding: 0 4px !important; opacity: 1; }
.top-search__input::-webkit-search-cancel-button { display: none; }
.top-search--open .top-search__close { width: 28px; opacity: 1; pointer-events: auto; }
.top-search__hits { position: absolute; top: calc(100% + 6px); right: 0; z-index: 30; width: 280px; padding: 6px; border: 1px solid var(--color-border-default); border-radius: 12px; background: var(--color-neutral-primary); }
.top-search__hits a { transition: background-color .15s ease; display: flex; flex-direction: column; gap: 2px; padding: 8px; border-radius: 8px; color: inherit; text-decoration: none; }
.top-search__hits a:hover { background: var(--color-neutral-primary-strong); }
.top-search__hits small { color: var(--color-body-subtle); }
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
