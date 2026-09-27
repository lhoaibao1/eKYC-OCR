<script setup lang="ts">
import { Check, ChevronDown } from "lucide-vue-next"
import { SelectContent, SelectItem, SelectItemIndicator, SelectItemText, SelectPortal, SelectRoot, SelectTrigger, SelectValue, SelectViewport } from "reka-ui"

export type SelectOption = { value: string; label: string }

const model = defineModel<string>()
withDefaults(defineProps<{ options: SelectOption[]; placeholder?: string; disabled?: boolean }>(), {
  placeholder: "Select",
  disabled: false,
})
</script>
<template>
  <SelectRoot v-model="model" :disabled="disabled">
    <SelectTrigger class="flex h-9 w-full items-center justify-between gap-2 rounded-md border border-border bg-surface px-3 text-sm text-foreground disabled:opacity-50" :aria-label="placeholder">
      <SelectValue :placeholder="placeholder" />
      <ChevronDown :size="16" class="shrink-0 text-muted" />
    </SelectTrigger>
    <SelectPortal>
      <SelectContent class="z-50 max-h-72 min-w-[var(--reka-select-trigger-width)] overflow-hidden rounded-md border border-border bg-surface shadow-md" position="popper" :side-offset="4">
        <SelectViewport class="p-1">
          <SelectItem v-for="option in options" :key="option.value" :value="option.value" class="relative flex cursor-pointer items-center rounded-sm py-1.5 pr-8 pl-2 text-sm outline-none data-[highlighted]:bg-background">
            <SelectItemText>{{ option.label }}</SelectItemText>
            <SelectItemIndicator class="absolute right-2"><Check :size="14" /></SelectItemIndicator>
          </SelectItem>
        </SelectViewport>
      </SelectContent>
    </SelectPortal>
  </SelectRoot>
</template>
