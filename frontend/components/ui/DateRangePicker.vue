<script setup lang="ts">
import { addDays, endOfMonth, format, parseISO, startOfMonth, startOfWeek, subMonths } from "date-fns"
import { Calendar } from "lucide-vue-next"
import { PopoverContent, PopoverPortal, PopoverRoot, PopoverTrigger } from "reka-ui"
import { formatDay } from "~/lib/format/date"

const from = defineModel<string>("from", { default: "" })
const to = defineModel<string>("to", { default: "" })
const open = ref(false)
const month = ref(from.value ? parseISO(from.value) : new Date())
const anchor = ref("")

// Quick ranges (owner, 2026-10-23: "k có lọc theo hôm nay, hôm qua, tuần trước này kia"); weeks start on Monday.
const ymd = (d: Date) => format(d, "yyyy-MM-dd")
const presets = computed(() => {
  const today = new Date()
  const week = startOfWeek(today, { weekStartsOn: 1 })
  const lastMonth = subMonths(today, 1)
  return [
    { label: "Hôm nay", from: ymd(today), to: ymd(today) },
    { label: "Hôm qua", from: ymd(addDays(today, -1)), to: ymd(addDays(today, -1)) },
    { label: "7 ngày qua", from: ymd(addDays(today, -6)), to: ymd(today) },
    { label: "Tuần này", from: ymd(week), to: ymd(today) },
    { label: "Tuần trước", from: ymd(addDays(week, -7)), to: ymd(addDays(week, -1)) },
    { label: "Tháng này", from: ymd(startOfMonth(today)), to: ymd(today) },
    { label: "Tháng trước", from: ymd(startOfMonth(lastMonth)), to: ymd(endOfMonth(lastMonth)) },
    { label: "30 ngày qua", from: ymd(addDays(today, -29)), to: ymd(today) },
  ]
})
const activePreset = computed(() => presets.value.find((p) => p.from === from.value && p.to === to.value)?.label ?? "")
function usePreset(p: { from: string; to: string }) {
  from.value = p.from
  to.value = p.to
  anchor.value = ""
  month.value = parseISO(p.from)
  open.value = false
}
function clearRange() {
  from.value = ""
  to.value = ""
  anchor.value = ""
  open.value = false
}

const label = computed(() => {
  if (activePreset.value) return activePreset.value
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
        <div class="drp">
        <div class="drp__presets">
          <button v-for="p in presets" :key="p.label" type="button" :aria-pressed="activePreset === p.label" @click="usePreset(p)">{{ p.label }}</button>
          <button type="button" class="drp__clear" :aria-pressed="!from && !to" @click="clearRange">Tất cả</button>
        </div>
        <div class="drp__cal">
          <CalendarMonth :month="month" :start="from" :end="to" @pick="pick" @shift-month="shift" />
          <p class="mt-2 text-[11px] text-muted">{{ from ? formatDay(from) : "Chọn ngày đầu" }} → {{ to ? formatDay(to) : "chọn ngày cuối" }}</p>
        </div>
        </div>
      </PopoverContent>
    </PopoverPortal>
  </PopoverRoot>
</template>
<style scoped>
.drp { display: flex !important; flex-direction: row !important; align-items: flex-start; gap: 12px; max-width: calc(100vw - 24px); }
.drp__cal { flex: none; }
.drp__presets { display: grid; align-content: start; gap: 2px; min-width: 124px; padding-right: 12px; border-right: 1px solid var(--hub-line, var(--color-border-default)); }
.drp__presets button { height: 32px; padding: 0 10px; border: 0; border-radius: 8px; background: transparent; color: inherit; font: inherit; font-size: .84rem; font-weight: 600; text-align: left; cursor: pointer; white-space: nowrap; }
.drp__presets button:hover { background: color-mix(in srgb, currentColor 7%, transparent); }
.drp__presets button[aria-pressed="true"] { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); }
.drp__clear { margin-top: 4px; }
@media (max-width: 560px) {
  .drp { flex-direction: column !important; }
  .drp__presets { grid-template-columns: repeat(3, 1fr); padding: 0 0 10px; border-right: 0; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
  .drp__presets button { text-align: center; padding: 0 4px; font-size: .8rem; }
}
</style>
