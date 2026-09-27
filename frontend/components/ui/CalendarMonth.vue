<script setup lang="ts">
import { eachDayOfInterval, endOfMonth, endOfWeek, format, isSameMonth, startOfMonth, startOfWeek } from "date-fns"
import { ChevronLeft, ChevronRight } from "lucide-vue-next"
import { formatMonth } from "~/lib/format/date"

const props = defineProps<{ month: Date; start?: string; end?: string; selected?: string }>()
const emit = defineEmits<{ pick: [string]; "shift-month": [number] }>()

const days = computed(() => {
  const start = startOfWeek(startOfMonth(props.month), { weekStartsOn: 1 })
  const end = endOfWeek(endOfMonth(props.month), { weekStartsOn: 1 })
  return eachDayOfInterval({ start, end })
})

function key(date: Date) {
  return format(date, "yyyy-MM-dd")
}
function inRange(date: Date) {
  const value = key(date)
  if (!props.start || !props.end) return false
  return value >= props.start && value <= props.end
}
</script>
<template>
  <div class="w-[17.5rem]">
    <div class="mb-2 flex items-center justify-between">
      <button class="grid size-8 place-items-center rounded-md hover:bg-background" type="button" aria-label="Tháng trước" @click="emit('shift-month', -1)"><ChevronLeft :size="16" /></button>
      <p class="text-sm font-medium">{{ formatMonth(month) }}</p>
      <button class="grid size-8 place-items-center rounded-md hover:bg-background" type="button" aria-label="Tháng sau" @click="emit('shift-month', 1)"><ChevronRight :size="16" /></button>
    </div>
    <div class="grid grid-cols-7 text-center text-[11px] font-medium text-muted">
      <span v-for="label in ['T2', 'T3', 'T4', 'T5', 'T6', 'T7', 'CN']" :key="label">{{ label }}</span>
    </div>
    <div class="mt-1 grid grid-cols-7 gap-y-1">
      <button
        v-for="date in days"
        :key="key(date)"
        type="button"
        class="mx-auto grid size-8 place-items-center rounded-md text-sm"
        :class="[
          isSameMonth(date, month) ? 'text-foreground' : 'text-muted/50',
          inRange(date) ? 'bg-accent-soft' : '',
          selected === key(date) || start === key(date) || end === key(date) ? 'bg-accent text-accent-foreground' : 'hover:bg-background',
        ]"
        @click="emit('pick', key(date))"
      >
        {{ format(date, "d") }}
      </button>
    </div>
  </div>
</template>
