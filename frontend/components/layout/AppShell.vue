<script setup lang="ts">
import HubFrame from "~/components/layout/HubFrame.vue"
import { Menu } from "lucide-vue-next"
import { controlNav } from "~/lib/navigation"
import SidebarNav from "~/components/layout/SidebarNav.vue"
import BreadcrumbBar from "~/components/layout/BreadcrumbBar.vue"
import NotificationMenu from "~/components/layout/NotificationMenu.vue"
import UserMenu from "~/components/layout/UserMenu.vue"
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

const props = defineProps<{ plane: "tenant" | "control" }>()
const ui = useUiStore()
const route = useRoute()
const mobileOpen = ref(false)
const tenantLayout = useNavLayout(() => props.plane === "tenant")
const groups = computed(() => (props.plane === "control" ? controlNav : []))
const menu = computed(() => (props.plane === "tenant" ? tenantLayout.menu.value : []))

if (import.meta.client) ui.hydrate()
if (import.meta.client) {
  watch(
    () => props.plane,
    (plane) => document.documentElement.classList.toggle("hub-astra", plane === "tenant"),
    { immediate: true },
  )
}
onBeforeUnmount(() => {
  if (import.meta.client) document.documentElement.classList.remove("hub-astra")
})
const stage = useQuery({
  queryKey: ["meta"],
  queryFn: () => api<{ data: { staging?: boolean; label?: string } }>("/api/v1/meta"),
  staleTime: 60_000,
})
watch(() => route.fullPath, () => {
  mobileOpen.value = false
})

// No greeting robot after signing in (owner, 2026-10-08); only forget the flag the sign-in buttons set.
onMounted(() => {
  try {
    sessionStorage.removeItem("hub_hello")
  } catch {}
})
</script>

<template>
  <HubFrame v-if="plane === 'tenant'" :groups="groups" :menu="menu" :staging="stage.data.value?.data.staging ? (stage.data.value?.data.label || 'STAGING') : ''">
    <slot />
  </HubFrame>

  <div v-else class="flex h-dvh min-h-0 overflow-hidden bg-background text-foreground plane-control">
    <aside
      class="hidden h-full min-w-0 shrink-0 border-r border-[#1c3148] bg-[#0e1a2b] text-[#d7e3f2] lg:flex lg:flex-col"
      :class="ui.sidebarCollapsed ? 'w-16 overflow-hidden' : 'w-60'"
    >
      <SidebarNav :groups="groups" plane="control" :collapsed="ui.sidebarCollapsed" />
    </aside>
    <div class="flex min-w-0 flex-1 flex-col">
      <header class="flex h-12 shrink-0 items-center gap-2 border-b border-border bg-surface px-3">
        <div class="min-w-0 flex-1">
          <BreadcrumbBar plane="control" />
        </div>
        <NotificationMenu />
        <UserMenu />
      </header>
      <p class="shrink-0 border-b border-border bg-[#f4f7fb] px-4 py-1.5 text-[11px] text-[#1d4e89] sm:px-6">
        Bàn điều hành. Quản lý doanh nghiệp, giấy phép, module và mức dùng. Đây không phải màn hình 3RDHub Vietnam.
      </p>
      <main class="min-h-0 flex-1 overflow-x-hidden overflow-y-auto">
        <div class="mx-auto w-full max-w-[96rem] p-3 sm:p-5">
          <slot />
        </div>
      </main>
    </div>
  </div>
</template>
