<script setup lang="ts">
import { parseISO } from "date-fns"
import { Calendar } from "lucide-vue-next"
import { PopoverContent, PopoverPortal, PopoverRoot, PopoverTrigger } from "reka-ui"
import { formatDay } from "~/lib/format/date"

const from = defineModel<string>("from", { default: "" })
const to = defineModel<string>("to", { default: "" })
const open = ref(false)
const month = ref(from.value ? parseISO(from.value) : new Date())
const anchor = ref("")

const label = computed(() => {
  if (from.value && to.value) return `${formatDay(from.value)} – ${formatDay(to.value)}`
  if (from.value) return formatDay(from.value)
  return "Chọn ngày"
})

function pick(value: string) {
  if (!anchor.value || (from.value && to.value)) {
    anchor.value = value
    from.value = value
    to.value = ""
    return
  }
  if (value < anchor.value) {
    from.value = value
    to.value = anchor.value
  } else {
    from.value = anchor.value
    to.value = value
  }
  anchor.value = ""
  open.value = false
}
function shift(amount: number) {
  month.value = new Date(month.value.getFullYear(), month.value.getMonth() + amount, 1)
}
</script>
<template>
  <PopoverRoot v-model:open="open">
    <PopoverTrigger class="flex h-9 w-full min-w-0 items-center justify-between gap-2 rounded-md border border-border bg-surface px-3 text-sm" type="button">
      <span class="truncate" :class="from ? 'text-foreground' : 'text-muted'">{{ label }}</span>
      <Calendar :size="16" class="shrink-0 text-muted" />
    </PopoverTrigger>
    <PopoverPortal>
      <PopoverContent class="z-50 rounded-lg border border-border bg-surface p-3 shadow-md" :side-offset="4" align="start">
        <CalendarMonth :month="month" :start="from" :end="to" @pick="pick" @shift-month="shift" />
        <p class="mt-2 text-[11px] text-muted">{{ from || "năm-tháng-ngày" }} đến {{ to || "năm-tháng-ngày" }}</p>
      </PopoverContent>
    </PopoverPortal>
  </PopoverRoot>
</template>
