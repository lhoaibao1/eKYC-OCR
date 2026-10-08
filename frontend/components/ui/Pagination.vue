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

function onSize(value: string) {
  emit("update:pageSize", Number(value))
}
</script>
<template>
  <div class="nova-pagination">
    <span class="nova-pagination__info">{{ props.start }}–{{ props.end }} trên {{ props.total }}</span>
    <div class="nova-pagination__controls">
      <div class="nova-pagination__info nova-pagination__size">
        Dòng
        <Select :model-value="String(pageSize)" :options="sizes.map((size) => ({ value: String(size), label: String(size) }))" placeholder="" @update:model-value="onSize" />
      </div>
      <button type="button" class="nova-page-btn" :disabled="!canPrevious" aria-label="Trang trước" @click="emit('previous')">Trước</button>
      <button type="button" class="nova-page-btn" :disabled="!canNext" aria-label="Trang sau" @click="emit('next')">Sau</button>
    </div>
  </div>
</template>
