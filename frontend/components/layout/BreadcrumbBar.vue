<script setup lang="ts">
import { controlNav, flatNav, tenantNav } from "~/lib/navigation"

const props = defineProps<{ plane: "tenant" | "control" }>()
const route = useRoute()
const current = computed(() => flatNav(props.plane === "control" ? controlNav : tenantNav).find((item) => item.to === route.path))
const home = computed(() => (props.plane === "control" ? "/control/dashboard" : "/app/dashboard"))
</script>
<template>
  <nav class="hidden min-w-0 items-center gap-1 text-sm sm:flex" aria-label="Đường dẫn">
    <NuxtLink :to="home" class="text-muted hover:text-foreground">{{ plane === "control" ? "Điều hành" : "Doanh nghiệp" }}</NuxtLink>
    <span class="text-muted">/</span>
    <span class="truncate font-medium">{{ current?.label ?? "Trang" }}</span>
  </nav>
</template>
