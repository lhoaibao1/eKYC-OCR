<script setup lang="ts">
import { controlNav, flatNav, tenantNav } from "~/lib/navigation"

const props = defineProps<{ plane: "tenant" | "control" }>()
const route = useRoute()
// Detail pages such as /campaigns/<id> take the label of the closest menu entry above them.
const current = computed(() => {
  const items = flatNav(props.plane === "control" ? controlNav : tenantNav)
  return items.find((item) => item.to === route.path) ?? items.filter((item) => route.path.startsWith(`${item.to}/`)).sort((a, b) => b.to.length - a.to.length)[0]
})
const home = computed(() => (props.plane === "control" ? "/control/dashboard" : "/dashboard"))
</script>
<template>
  <nav class="hidden min-w-0 items-center gap-1 text-sm sm:flex" aria-label="Đường dẫn">
    <NuxtLink :to="home" class="text-muted hover:text-foreground">{{ plane === "control" ? "Điều hành" : "3RDHub Vietnam" }}</NuxtLink>
    <span class="text-muted">/</span>
    <!-- Account pages are not in the menu: they read "Tài khoản", not "Trang" (Prod review, 2026-11-12). -->
    <span class="truncate font-medium">{{ current?.label ?? (route.path.startsWith("/account") ? "Tài khoản" : "Trang") }}</span>
  </nav>
</template>
