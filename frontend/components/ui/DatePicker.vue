<script setup lang="ts">
import { format, parseISO } from "date-fns"
import { Calendar } from "lucide-vue-next"
import { PopoverContent, PopoverPortal, PopoverRoot, PopoverTrigger } from "reka-ui"
import { formatDay } from "~/lib/format/date"

const model = defineModel<string>({ default: "" })
const open = ref(false)
const month = ref(model.value ? parseISO(model.value) : new Date())

function pick(value: string) {
  model.value = value
  open.value = false
}
function shift(amount: number) {
  month.value = amount < 0 ? new Date(month.value.getFullYear(), month.value.getMonth() - 1, 1) : new Date(month.value.getFullYear(), month.value.getMonth() + 1, 1)
}
watch(open, (value) => {
  if (value) month.value = model.value ? parseISO(model.value) : new Date()
})
</script>
<template>
  <PopoverRoot v-model:open="open">
    <PopoverTrigger class="flex h-9 w-full items-center justify-between rounded-md border border-border bg-surface px-3 text-sm" type="button">
      <span :class="model ? 'text-foreground' : 'text-muted'">{{ model ? formatDay(model) : "Chọn ngày" }}</span>
      <Calendar :size="16" class="text-muted" />
    </PopoverTrigger>
    <PopoverPortal>
      <PopoverContent class="z-50 rounded-lg border border-border bg-surface p-3 shadow-md" :side-offset="4" align="start">
        <CalendarMonth :month="month" :selected="model" @pick="pick" @shift-month="shift" />
        <p class="mt-2 text-[11px] text-muted">Lưu dạng {{ model || format(new Date(), "yyyy-MM-dd") }}</p>
      </PopoverContent>
    </PopoverPortal>
  </PopoverRoot>
</template>
