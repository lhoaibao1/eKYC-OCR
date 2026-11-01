<script setup lang="ts">
import { ChevronLeft } from "lucide-vue-next"
import { goBack as backTo } from "~/composables/useAppBack"

// Pinned title bar (assets/mobile-app.css .mx-bar) for a screen whose top is not an MxHero, e.g. a campaign's cover:
// it shows once the element `under` has scrolled up behind where the bar sits.
const props = withDefaults(defineProps<{ title: string; under: string; fallback?: string }>(), { fallback: "/menu" })
const pinned = ref(false)
function check() {
  const el = document.querySelector(props.under)
  pinned.value = !!el && el.getBoundingClientRect().bottom < 80
  document.documentElement.classList.toggle("mx-pinned", pinned.value)
}
onMounted(() => {
  window.addEventListener("scroll", check, { capture: true, passive: true })
  check()
})
onBeforeUnmount(() => {
  window.removeEventListener("scroll", check, { capture: true })
  document.documentElement.classList.remove("mx-pinned")
})
</script>
<template>
  <Teleport to="body">
    <div class="mx-bar" :hidden="!pinned">
      <button type="button" class="mx-iconbtn" aria-label="Quay lại" @click="backTo(fallback)"><ChevronLeft :size="22" :stroke-width="2.3" /></button>
      <h1>{{ title }}</h1>
    </div>
  </Teleport>
</template>
