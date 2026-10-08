<script setup lang="ts">
// A price box (owner, 2026-10-07): đồng show thousands as you type (230.000); a percent takes "3,7", "3.7" or
// "3,7%". The model is the stored number — đồng, or basis points for a percent (370 = 3,7 %) — or null when empty
// or unreadable.
const props = defineProps<{ kind: "fixed" | "percent"; placeholder?: string }>()
const model = defineModel<number | null>({ default: null })

const dots = new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 0 })
function show(v: number | null): string {
  if (v === null || v === undefined) return ""
  if (props.kind === "percent") return String(v / 100).replace(".", ",")
  return dots.format(v)
}
const text = ref(show(model.value))
watch(model, (v) => {
  if (read(text.value) !== v) text.value = show(v)
})
watch(() => props.kind, () => { model.value = read(text.value) })

function read(t: string): number | null {
  const raw = t.trim()
  if (!raw) return null
  if (props.kind === "percent") {
    const n = Number(raw.replace(/%/g, "").replace(/\s/g, "").replace(",", "."))
    return Number.isFinite(n) && n >= 0 && n <= 100 ? Math.round(n * 100) : null
  }
  const digits = raw.replace(/[^\d]/g, "")
  return digits ? Number(digits) : null
}
function onInput(e: Event) {
  const el = e.target as HTMLInputElement
  if (props.kind === "fixed") {
    const digits = el.value.replace(/[^\d]/g, "")
    el.value = digits ? dots.format(Number(digits)) : ""
  } else {
    el.value = el.value.replace(/[^\d.,%\s]/g, "")
  }
  text.value = el.value
  model.value = read(el.value)
}
const bad = computed(() => text.value.trim() !== "" && model.value === null)
</script>
<template>
  <span class="ri" :class="{ 'ri--bad': bad }">
    <input :value="text" class="ri__input h-9 w-full rounded-md border border-border bg-surface px-3 text-sm text-foreground placeholder:text-muted" inputmode="decimal" :placeholder="placeholder" @input="onInput" />
    <span class="ri__unit">{{ kind === "percent" ? "%" : "đ" }}</span>
  </span>
</template>
<style scoped>
.ri { position: relative; display: block; min-width: 0; }
.ri__input { width: 100% !important; min-width: 0 !important; padding-right: 34px !important; }
.ri__unit { position: absolute; right: 14px; top: 50%; transform: translateY(-50%); color: var(--hub-muted, var(--color-body-subtle)); font-size: .85rem; pointer-events: none; }
.ri--bad .ri__input { border-color: #dc2626 !important; }
</style>
