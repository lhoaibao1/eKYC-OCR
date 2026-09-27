<script setup lang="ts">
import { X } from "lucide-vue-next"

const store = useToastStore()
const tone: Record<string, string> = {
  success: "border-success/30",
  error: "border-danger/30",
  warning: "border-warning/30",
  info: "border-info/30",
}
</script>
<template>
  <div class="pointer-events-none fixed right-3 bottom-3 z-[60] flex w-[min(100%-1.5rem,22rem)] flex-col gap-2">
    <article v-for="item in store.items" :key="item.id" class="pointer-events-auto rounded-lg border bg-surface p-3 shadow-md" :class="tone[item.tone]">
      <div class="flex items-start gap-2">
        <div class="min-w-0 flex-1">
          <p class="text-sm font-medium">{{ item.title }}</p>
          <p v-if="item.description" class="mt-0.5 text-xs text-muted">{{ item.description }}</p>
        </div>
        <button class="grid size-6 place-items-center text-muted" type="button" aria-label="Đóng" @click="store.dismiss(item.id)"><X :size="14" /></button>
      </div>
    </article>
  </div>
</template>
