<script setup lang="ts">
import { Bell } from "lucide-vue-next"
import { moduleLabel } from "~/lib/copy"

const route = useRoute()
const locked = computed(() => (typeof route.query.locked === "string" ? route.query.locked : ""))
</script>
<template>
  <DropdownMenu>
    <DropdownMenuTrigger>
      <Button variant="ghost" size="icon" type="button" class="hub-press" aria-label="Thông báo">
        <Bell :size="16" />
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent>
      <DropdownMenuLabel>Thông báo</DropdownMenuLabel>
      <p v-if="locked" class="px-2 py-1.5 text-sm">{{ moduleLabel(locked) }} không có trong giấy phép này.</p>
      <p v-else class="px-2 py-1.5 text-sm text-muted">Chưa có thông báo.</p>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
