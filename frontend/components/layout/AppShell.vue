<script setup lang="ts">
import { Menu, PanelLeft } from "lucide-vue-next"
import { controlNav, tenantNav } from "~/lib/navigation"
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
const groups = computed(() => (props.plane === "control" ? controlNav : tenantNav))
const flow = [
  { label: "Nhà quảng cáo", to: "/app/advertisers" },
  { label: "Dự án", to: "/app/projects" },
  { label: "Chiến dịch", to: "/app/campaigns" },
  { label: "Publisher", to: "/app/publishers" },
  { label: "Link theo dõi", to: "/app/tracking" },
  { label: "Lượt click", to: "/app/clicks" },
  { label: "Chuyển đổi", to: "/app/conversions" },
  { label: "Postback", to: "/app/postback" },
  { label: "Hoa hồng", to: "/app/commission" },
  { label: "Sổ hoa hồng", to: "/app/ledger" },
  { label: "Thanh toán", to: "/app/payments" },
]

if (import.meta.client) ui.hydrate()
const stage = useQuery({
  queryKey: ["meta"],
  queryFn: () => api<{ data: { staging?: boolean; label?: string } }>("/api/v1/meta"),
  staleTime: 60_000,
})
const tenant = useTenantStore()
watch(
  () => tenant.context?.branding,
  (brand) => {
    if (!import.meta.client) return
    const root = document.documentElement
    if (brand?.primary_color) root.style.setProperty("--color-accent", brand.primary_color)
    else root.style.removeProperty("--color-accent")
    if (brand?.secondary_color) root.style.setProperty("--color-accent-soft", brand.secondary_color)
    else root.style.removeProperty("--color-accent-soft")
  },
  { immediate: true },
)
watch(() => route.fullPath, () => {
  mobileOpen.value = false
})
function onFlow(path: string) {
  return route.path === path || route.path.startsWith(`${path}/`)
}
</script>

<template>
  <div class="flex h-dvh min-h-0 overflow-hidden bg-background text-foreground" :class="plane === 'control' ? 'plane-control' : 'plane-network'">
    <aside
      class="hidden h-full min-w-0 shrink-0 border-r lg:flex lg:flex-col"
      :class="[
        ui.sidebarCollapsed ? 'w-16 overflow-hidden' : 'w-60',
        plane === 'control' ? 'border-[#1c3148] bg-[#0e1a2b] text-[#d7e3f2]' : 'border-[#1a3330] bg-[#10221e] text-[#e6f3ef]',
      ]"
    >
      <SidebarNav :groups="groups" :plane="plane" :collapsed="ui.sidebarCollapsed" />
    </aside>

    <div class="flex min-w-0 flex-1 flex-col">
      <header class="flex h-12 shrink-0 items-center gap-2 border-b border-border bg-surface px-3">
        <div class="lg:hidden">
          <Button variant="ghost" size="icon" type="button" aria-label="Mở menu" :aria-expanded="mobileOpen" @click="mobileOpen = true">
            <Menu :size="16" />
          </Button>
        </div>
        <div class="hidden lg:block">
          <Button
            variant="ghost"
            size="icon"
            type="button"
            :aria-label="ui.sidebarCollapsed ? 'Mở rộng menu' : 'Thu gọn menu'"
            :aria-pressed="ui.sidebarCollapsed"
            @click="ui.toggleSidebar()"
          >
            <PanelLeft :size="16" />
          </Button>
        </div>
        <span
          class="hidden shrink-0 rounded-md px-1.5 py-0.5 text-[11px] font-semibold sm:inline"
          :class="plane === 'control' ? 'bg-[#e7eef6] text-[#1d4e89]' : 'bg-accent-soft text-accent'"
        >
          {{ plane === "control" ? "Điều hành" : "Mạng lưới" }}
        </span>
        <div class="min-w-0 flex-1">
          <BreadcrumbBar :plane="plane" />
        </div>
        <NotificationMenu />
        <Badge v-if="stage.data.value?.data.staging" tone="warning">{{ stage.data.value.data.label || "STAGING" }}</Badge>
        <UserMenu />
      </header>
      <nav v-if="plane === 'tenant'" class="flex shrink-0 gap-1 overflow-x-auto border-b border-border bg-surface px-3 py-1.5" aria-label="Luồng affiliate">
        <NuxtLink
          v-for="(step, index) in flow"
          :key="step.to"
          :to="step.to"
          class="inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-1 text-[11px] font-medium"
          :class="onFlow(step.to) ? 'bg-accent-soft text-accent' : 'text-muted hover:text-foreground'"
        >
          <span class="tabular-nums text-[10px] opacity-60">{{ index + 1 }}</span>
          {{ step.label }}
        </NuxtLink>
      </nav>
      <p v-else class="shrink-0 border-b border-border bg-[#f4f7fb] px-4 py-1.5 text-[11px] text-[#1d4e89] sm:px-6">
        Bàn điều hành. Quản lý doanh nghiệp, giấy phép, module và mức dùng. Đây không phải màn hình mạng affiliate.
      </p>
      <main class="min-h-0 flex-1 overflow-x-hidden overflow-y-auto">
        <div class="mx-auto w-full max-w-[96rem] p-3 sm:p-5">
          <slot />
        </div>
      </main>
    </div>

    <Sheet v-model:open="mobileOpen">
      <SheetContent :panel-class="plane === 'control' ? 'border-[#1c3148] bg-[#0e1a2b] text-[#d7e3f2]' : 'border-[#1a3330] bg-[#10221e] text-[#e6f3ef]'">
        <SidebarNav class="min-h-0 flex-1" :groups="groups" :plane="plane" @navigate="mobileOpen = false" />
      </SheetContent>
    </Sheet>
  </div>
</template>
