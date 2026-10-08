<script setup lang="ts">
import { fieldKey } from "~/lib/field"

defineProps<{ label: string; error?: string }>()
const id = useId()
provide(fieldKey, reactive({ id: `f-${id}`, claimed: false }))
</script>
<template>
  <div class="nova-field">
    <label class="nova-field__label" :for="`f-${id}`">{{ label }}</label>
    <slot />
    <span v-if="error" class="nova-pagehead__desc" style="color: var(--color-fg-danger-strong)">{{ error }}</span>
  </div>
</template>
