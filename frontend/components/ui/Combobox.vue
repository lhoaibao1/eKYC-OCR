<script setup lang="ts">
import { useFieldId } from "~/lib/field"
import { Check, Plus, X } from "lucide-vue-next"
import { ChevronDown, ChevronUp } from "lucide"
import { ComboboxAnchor, ComboboxContent, ComboboxEmpty, ComboboxInput, ComboboxItem, ComboboxItemIndicator, ComboboxPortal, ComboboxRoot, ComboboxTrigger, ComboboxViewport } from "reka-ui"
import type { SelectOption } from "~/components/ui/Select.vue"
import { fold } from "~/lib/fold"

// Type-to-search picker. Matching ignores Vietnamese accents ("ha noi" finds "Hà Nội").
// allowCustom lets the person keep what they typed when it is not in the list.
const model = defineModel<string>({ default: "" })
const props = withDefaults(defineProps<{ options: SelectOption[]; placeholder?: string; disabled?: boolean; allowCustom?: boolean; clearable?: boolean; fieldId?: string }>(), {
  placeholder: "Gõ để tìm",
  disabled: false,
  allowCustom: false,
  clearable: true,
})
const fieldId = useFieldId(() => props.fieldId)
const open = ref(false)
const search = ref("")

const indexed = computed(() => props.options.map((o) => ({ ...o, name: fold(`${o.label} ${o.value}`), key: fold(`${o.label} ${o.value} ${o.hint ?? ""}`) })))
// Matches in the name come first (names starting with the text before the rest), then matches only in the hint.
const filtered = computed(() => {
  const needle = fold(search.value)
  const words = needle.split(/\s+/).filter(Boolean)
  if (!words.length) return indexed.value
  const rank = (o: { name: string }) => (o.name.startsWith(needle) ? 0 : words.every((w) => o.name.includes(w)) ? 1 : 2)
  return indexed.value
    .filter((o) => words.every((w) => o.key.includes(w)))
    .map((o) => ({ o, r: rank(o) }))
    .sort((a, b) => a.r - b.r)
    .map(({ o }) => o)
})
const customText = computed(() => search.value.trim())
const showCustom = computed(() => props.allowCustom && customText.value !== "" && !props.options.some((o) => fold(o.label) === fold(customText.value)))
watch(open, (value) => {
  if (!value) search.value = ""
})
function labelFor(value: string) {
  return props.options.find((option) => option.value === value)?.label ?? (props.allowCustom ? value : "")
}
const selected = computed(() => props.options.find((o) => o.value === model.value))
function clear() {
  model.value = ""
  search.value = ""
}
</script>
<template>
  <ComboboxRoot v-model="model" v-model:open="open" ignore-filter open-on-click :disabled="disabled">
    <ComboboxAnchor class="hub-field hub-combo" :data-state="open ? 'open' : 'closed'" :data-disabled="disabled || undefined">
      <img v-if="selected?.icon && !open" :src="selected.icon" alt="" class="hub-combo__icon" />
      <ComboboxInput
        :key="labelFor(model)"
        :id="fieldId"
        class="hub-combo__input"
        :placeholder="placeholder"
        :display-value="() => labelFor(model)"
        :disabled="disabled"
        @input="search = ($event.target as HTMLInputElement).value"
      />
      <button v-if="clearable && model && !disabled" type="button" class="hub-combo__clear" aria-label="Bỏ chọn" @click.stop="clear"><X :size="14" /></button>
      <ComboboxTrigger class="hub-combo__trigger" aria-label="Mở danh sách" :disabled="disabled">
        <AnimatedIcon :icon="open ? ChevronUp : ChevronDown" :size="16" class="hub-field__chevron" />
      </ComboboxTrigger>
    </ComboboxAnchor>
    <ComboboxPortal>
      <ComboboxContent class="hub-pop hub-list" position="popper" :side-offset="4">
        <ComboboxViewport class="hub-list__viewport">
          <ComboboxItem v-if="showCustom" :value="customText" class="hub-list__item hub-list__item--custom">
            <Plus :size="14" /><span class="truncate">Dùng “{{ customText }}”</span>
          </ComboboxItem>
          <ComboboxEmpty v-if="!showCustom" class="hub-list__empty">Không có kết quả</ComboboxEmpty>
          <ComboboxItem v-for="option in filtered" :key="option.value" :value="option.value" class="hub-list__item">
            <img v-if="option.icon" :src="option.icon" alt="" class="hub-list__icon" loading="lazy" />
            <span class="hub-list__text">
              <span class="truncate">{{ option.label }}</span>
              <small v-if="option.hint" class="truncate">{{ option.hint }}</small>
            </span>
            <ComboboxItemIndicator class="hub-list__check"><Check :size="14" /></ComboboxItemIndicator>
          </ComboboxItem>
        </ComboboxViewport>
      </ComboboxContent>
    </ComboboxPortal>
  </ComboboxRoot>
</template>
