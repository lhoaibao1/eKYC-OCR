<script setup lang="ts">
const props = defineProps<{
  start: number
  end: number
  total: number
  pageSize: number
  canPrevious: boolean
  canNext: boolean
}>()
const emit = defineEmits<{ previous: []; next: []; "update:pageSize": [number] }>()
const sizes = [5, 10, 20, 50]

function onSize(event: Event) {
  emit("update:pageSize", Number((event.target as HTMLSelectElement).value))
}
</script>
<template>
  <div class="flex flex-wrap items-center justify-between gap-2 border-t border-border px-3 py-2">
    <p class="text-xs text-muted">{{ props.start }}–{{ props.end }} trên {{ props.total }}</p>
    <div class="flex items-center gap-2">
      <label class="flex items-center gap-2 text-xs text-muted">
        Dòng
        <select class="h-8 rounded-md border border-border bg-surface px-2 text-sm text-foreground" :value="String(pageSize)" @change="onSize">
          <option v-for="size in sizes" :key="size" :value="String(size)">{{ size }}</option>
        </select>
      </label>
      <Button variant="outline" size="sm" type="button" :disabled="!canPrevious" @click="emit('previous')">Trước</Button>
      <Button variant="outline" size="sm" type="button" :disabled="!canNext" @click="emit('next')">Sau</Button>
    </div>
  </div>
</template>
