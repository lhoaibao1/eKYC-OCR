<script setup lang="ts">
import { ChevronLeft } from "lucide-vue-next"
import { goBack as backTo } from "~/composables/useAppBack"

// Title row of an Aurora phone screen: a round glass back button (when it is not a tab), the title and a sub line.
const props = withDefaults(defineProps<{ title: string; sub?: string; back?: boolean; fallback?: string }>(), { back: false, fallback: "/dashboard" })
const emit = defineEmits<{ back: [] }>()
const attrs = useAttrs()
function goBack() {
  if (attrs.onBack) emit("back")
  else backTo(props.fallback)
}
</script>
<template>
  <header class="au-head">
    <button v-if="back" type="button" class="au-round" aria-label="Quay lại" @click="goBack"><ChevronLeft :size="22" :stroke-width="2.2" /></button>
    <div class="au-head__text"><h1>{{ title }}</h1><span v-if="sub" class="au-head__sub">{{ sub }}</span></div>
    <slot />
  </header>
</template>
