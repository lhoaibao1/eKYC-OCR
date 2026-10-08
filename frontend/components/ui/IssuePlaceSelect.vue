<script setup lang="ts">
// Where the ID card was issued. The list covers CCCD authorities and provincial police; anything else
// (an old ID card from a former province) can be typed as is.
const model = defineModel<string>({ default: "" })
defineProps<{ disabled?: boolean }>()
const issuers = useIDIssuers()
const options = computed(() => (issuers.data.value?.data ?? []).map((v) => ({ value: v, label: v })))
</script>
<template>
  <Combobox v-model="model" :options="options" placeholder="Gõ để tìm, ví dụ Cục Cảnh sát" allow-custom :disabled="disabled" />
</template>
