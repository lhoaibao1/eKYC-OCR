<script setup lang="ts">
import { useFieldId } from "~/lib/field"
import { Check } from "lucide-vue-next"
import { ChevronDown, ChevronUp } from "lucide"
import { SelectContent, SelectItem, SelectItemIndicator, SelectItemText, SelectPortal, SelectRoot, SelectTrigger, SelectValue, SelectViewport } from "reka-ui"

export type SelectOption = { value: string; label: string; hint?: string; icon?: string }

defineOptions({ inheritAttrs: false })
const model = defineModel<string>({ default: "" })
const props = withDefaults(defineProps<{ options: SelectOption[]; placeholder?: string; disabled?: boolean; searchable?: boolean | "auto" }>(), {
  placeholder: "Chọn",
  disabled: false,
  searchable: "auto",
})
// Long lists become a type-to-search field (accent-insensitive) instead of a plain dropdown.
const useSearch = computed(() => props.searchable === true || (props.searchable === "auto" && props.options.length > 8))
const attrs = useAttrs()
const open = ref(false)
const fieldId = useFieldId(() => attrs.id)
const searchPlaceholder = computed(() => (props.placeholder && props.placeholder !== "Chọn" ? props.placeholder : "Gõ để tìm"))

// Reka reserves "" for "nothing selected", so an option whose value is "" (a placeholder row, or a real
// choice such as "Tất cả") is carried under its own token and mapped back on the way out.
const EMPTY = "__hub_empty__"
const emptyOption = computed(() => props.options.some((o) => o.value === ""))
const inner = computed({
  get: () => (model.value ? model.value : emptyOption.value || props.placeholder ? EMPTY : ""),
  set: (value: string) => {
    model.value = value === EMPTY ? "" : value
  },
})
const rows = computed(() => {
  const list = props.options.map((o) => (o.value === "" ? { ...o, value: EMPTY } : o))
  return props.placeholder && !emptyOption.value ? [{ value: EMPTY, label: props.placeholder }, ...list] : list
})
</script>
<template>
  <Combobox
    v-if="useSearch"
    v-model="model"
    v-bind="$attrs"
    :options="options"
    :placeholder="searchPlaceholder"
    :disabled="disabled"
    :clearable="!emptyOption"
    :field-id="fieldId"
  />
  <SelectRoot v-else v-model="inner" v-model:open="open" :disabled="disabled">
    <SelectTrigger v-bind="$attrs" :id="fieldId" class="hub-field hub-select-trigger" :aria-label="($attrs['aria-label'] as string) || placeholder || undefined">
      <span class="hub-field__value" :class="{ 'hub-field__value--muted': !model && !emptyOption }"><SelectValue :placeholder="placeholder" /></span>
      <AnimatedIcon :icon="open ? ChevronUp : ChevronDown" :size="16" class="hub-field__chevron" />
    </SelectTrigger>
    <SelectPortal>
      <SelectContent class="hub-pop hub-list" position="popper" :side-offset="4">
        <SelectViewport class="hub-list__viewport">
          <SelectItem v-for="row in rows" :key="row.value" :value="row.value" class="hub-list__item" :class="{ 'hub-list__item--muted': row.value === EMPTY && !emptyOption }">
            <SelectItemText>{{ row.label }}</SelectItemText>
            <SelectItemIndicator class="hub-list__check"><Check :size="14" /></SelectItemIndicator>
          </SelectItem>
        </SelectViewport>
      </SelectContent>
    </SelectPortal>
  </SelectRoot>
</template>
