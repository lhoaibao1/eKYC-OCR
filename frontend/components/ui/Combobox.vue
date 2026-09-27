<script setup lang="ts">
import { Check, ChevronsUpDown } from "lucide-vue-next"
import { ComboboxAnchor, ComboboxContent, ComboboxEmpty, ComboboxInput, ComboboxItem, ComboboxItemIndicator, ComboboxPortal, ComboboxRoot, ComboboxTrigger, ComboboxViewport } from "reka-ui"
import type { SelectOption } from "~/components/ui/Select.vue"

const model = defineModel<string>({ default: "" })
const props = withDefaults(defineProps<{ options: SelectOption[]; placeholder?: string }>(), { placeholder: "Search" })
const open = ref(false)
const search = ref("")
const filtered = computed(() => {
  const needle = search.value.trim().toLowerCase()
  if (!needle) return props.options
  return props.options.filter((option) => option.label.toLowerCase().includes(needle) || option.value.toLowerCase().includes(needle))
})
function labelFor(value: string) {
  return props.options.find((option) => option.value === value)?.label ?? ""
}
</script>
<template>
  <ComboboxRoot v-model="model" v-model:open="open" ignore-filter>
    <ComboboxAnchor class="flex h-9 w-full items-center rounded-md border border-border bg-surface px-2">
      <ComboboxInput
        class="h-full min-w-0 flex-1 bg-transparent px-1 text-sm outline-none placeholder:text-muted"
        :placeholder="placeholder"
        :display-value="() => labelFor(model)"
        @input="search = ($event.target as HTMLInputElement).value"
      />
      <ComboboxTrigger class="grid size-7 place-items-center text-muted" aria-label="Mở danh sách">
        <ChevronsUpDown :size="16" />
      </ComboboxTrigger>
    </ComboboxAnchor>
    <ComboboxPortal>
      <ComboboxContent class="z-50 max-h-72 w-[var(--reka-combobox-trigger-width)] overflow-hidden rounded-md border border-border bg-surface shadow-md" position="popper" :side-offset="4">
        <ComboboxViewport class="p-1">
          <ComboboxEmpty class="px-2 py-3 text-sm text-muted">No matches</ComboboxEmpty>
          <ComboboxItem v-for="option in filtered" :key="option.value" :value="option.value" class="relative flex cursor-pointer items-center rounded-sm py-1.5 pr-8 pl-2 text-sm outline-none data-[highlighted]:bg-background">
            <span class="truncate">{{ option.label }}</span>
            <ComboboxItemIndicator class="absolute right-2"><Check :size="14" /></ComboboxItemIndicator>
          </ComboboxItem>
        </ComboboxViewport>
      </ComboboxContent>
    </ComboboxPortal>
  </ComboboxRoot>
</template>
