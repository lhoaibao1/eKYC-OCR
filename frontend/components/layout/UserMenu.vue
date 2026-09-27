<script setup lang="ts">
import { LogOut } from "lucide-vue-next"
import { queryClient } from "~/lib/query/client"
import { api } from "~/lib/api/client"

const session = useSessionStore()
const tenant = useTenantStore()
const busy = ref(false)
const initial = computed(() => (session.user?.email || "A").slice(0, 1).toUpperCase())

async function logout() {
  busy.value = true
  try {
    await api("/api/v1/auth/logout", { method: "POST" })
  } catch {
    // The session is cleared locally even if the server is already expired.
  }
  session.reset()
  tenant.reset()
  queryClient.clear()
  await navigateTo("/login")
}
</script>
<template>
  <DropdownMenu>
    <DropdownMenuTrigger>
      <Button variant="ghost" type="button" class="max-w-[10rem] px-2 sm:max-w-[14rem]" aria-label="Tài khoản">
        <span class="grid size-6 shrink-0 place-items-center rounded-full bg-accent-soft text-[11px] font-semibold text-accent">{{ initial }}</span>
        <span class="hidden truncate sm:inline">{{ session.user?.email || "Tài khoản" }}</span>
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent>
      <DropdownMenuLabel>{{ session.user?.display_name || session.user?.email }}</DropdownMenuLabel>
      <p class="px-2 pb-1 text-xs text-muted">{{ session.platformRole === "owner" ? "Chủ nền tảng" : session.platformRole || tenant.context?.tenant?.name || "Đã đăng nhập" }}</p>
      <DropdownMenuSeparator />
      <DropdownMenuItem :disabled="busy" @click="logout">
        <LogOut :size="16" /> Đăng xuất
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
