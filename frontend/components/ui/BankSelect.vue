<script setup lang="ts">
// Bank picker from the VietQR list. Stores the short name (e.g. "VietinBank"); an older free-text value stays
// selectable so nothing typed before is lost.
const model = defineModel<string>({ default: "" })
defineProps<{ disabled?: boolean }>()
const banks = useBanks()
const options = computed(() => {
  const list = (banks.data.value?.data ?? []).map((b) => ({ value: b.short_name, label: b.short_name, hint: b.name, icon: b.logo }))
  if (model.value && !list.some((o) => o.value === model.value)) list.unshift({ value: model.value, label: model.value, hint: "Đã nhập trước đây", icon: "" })
  return list
})
</script>
<template>
  <Combobox v-model="model" :options="options" placeholder="Gõ tên ngân hàng, ví dụ Vietcombank" :disabled="disabled" />
</template>
