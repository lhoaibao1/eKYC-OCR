<script setup lang="ts">
// Permanent address as three parts: province, ward/commune (two-level map since 1 July 2025) and street.
// The value is still one string "street, ward, province" so existing storage and contracts keep working;
// an older free-text address loads into the street field.
const model = defineModel<string>({ default: "" })
defineProps<{ disabled?: boolean }>()
const provinces = useProvinces()
const provinceCode = ref<number | null>(null)
const wards = useWards(provinceCode)
const province = ref("")
const ward = ref("")
const street = ref("")

let applying = false
function parse(value: string) {
  const list = provinces.data.value?.data ?? []
  const parts = value.split(",").map((p) => p.trim()).filter(Boolean)
  const last = parts[parts.length - 1] ?? ""
  const match = list.find((p) => p.name === last)
  applying = true
  if (match) {
    province.value = match.name
    provinceCode.value = match.code
    ward.value = parts.length >= 2 ? parts[parts.length - 2]! : ""
    street.value = parts.slice(0, -2).join(", ")
  } else {
    province.value = ""
    provinceCode.value = null
    ward.value = ""
    street.value = value
  }
  nextTick(() => (applying = false))
}
function compose() {
  return [street.value.trim(), ward.value, province.value].filter(Boolean).join(", ")
}
watch(() => model.value, (value) => {
  if (value !== compose()) parse(value || "")
}, { immediate: true })
// The province list may arrive after the value: split the address again once it is here.
watch(() => provinces.data.value, (list) => {
  if (list && !province.value && model.value) parse(model.value)
})
watch([province, ward, street], () => {
  if (applying) return
  const next = compose()
  if (next !== model.value) model.value = next
})
watch(province, (name, old) => {
  const p = (provinces.data.value?.data ?? []).find((x) => x.name === name)
  provinceCode.value = p?.code ?? null
  if (!applying && old && name !== old) ward.value = ""
})
const provinceOptions = computed(() => (provinces.data.value?.data ?? []).map((p) => ({ value: p.name, label: p.name })))
const wardOptions = computed(() => (wards.data.value?.data ?? []).map((w) => ({ value: w.name, label: w.name })))
</script>
<template>
  <div class="addr">
    <Combobox v-model="province" :options="provinceOptions" placeholder="Tỉnh / Thành phố" :disabled="disabled" aria-label="Tỉnh / Thành phố" />
    <Combobox v-model="ward" :options="wardOptions" :placeholder="provinceCode ? 'Phường / Xã' : 'Chọn tỉnh trước'" :disabled="disabled || !provinceCode" aria-label="Phường / Xã" />
    <Input v-model="street" class="addr__street" placeholder="Số nhà, tên đường, thôn/ấp…" :disabled="disabled" aria-label="Số nhà, tên đường" />
  </div>
</template>
<style scoped>
.addr { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 8px; }
.addr__street { grid-column: 1 / -1; }
</style>
