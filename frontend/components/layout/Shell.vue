<script setup lang="ts">
import { LogOut } from "lucide-vue-next"
defineProps<{ title: string; items: { to: string; label: string }[] }>()
const session = useSessionStore()
async function logout() {
  await api("/api/v1/auth/logout", { method: "POST" })
  session.reset()
  useTenantStore().reset()
  await navigateTo("/auth/login")
}
</script>
<template>
  <div class="grid min-h-screen grid-cols-1 md:grid-cols-[220px_1fr]">
    <aside class="bg-ink text-paper">
      <div class="px-4 py-5">
        <p class="text-xs uppercase tracking-[0.18em] text-paper/60">Affiliate SaaS</p>
        <p class="mt-1 text-lg font-semibold">{{ title }}</p>
      </div>
      <nav class="grid px-2 pb-6">
        <NuxtLink v-for="item in items" :key="item.to" :to="item.to" class="rounded px-3 py-2 text-sm text-paper/80 hover:bg-white/10" active-class="bg-white/10 text-paper">
          {{ item.label }}
        </NuxtLink>
      </nav>
    </aside>
    <div>
      <header class="flex items-center justify-between border-b border-line px-6 py-3">
        <p class="text-sm">{{ session.user?.email }}</p>
        <button class="inline-flex items-center gap-2 text-sm" type="button" @click="logout"><LogOut :size="16" /> Sign out</button>
      </header>
      <main class="p-6"><slot /></main>
    </div>
  </div>
</template>
