<script setup lang="ts">
import { ChevronLeft } from "lucide-vue-next"
import { goBack as backTo } from "~/composables/useAppBack"

// Gradient header of a phone screen (assets/mobile-app.css .mx-hero). Back goes to the previous app page.
// The title row stays pinned (.mx-bar) once the header starts to scroll off; the rest of the header scrolls away.
const props = withDefaults(defineProps<{ title: string; sub?: string; back?: boolean; short?: boolean; fallback?: string }>(), { back: true, fallback: "/menu" })
const goBack = () => backTo(props.fallback)
const hero = ref<HTMLElement>()
const pinned = ref(false)
function check() {
  const top = hero.value?.getBoundingClientRect().top ?? 0
  pinned.value = top < -1
  document.documentElement.classList.toggle("mx-pinned", pinned.value)
}
onMounted(() => {
  document.documentElement.classList.add("mx-hero-page")
  window.addEventListener("scroll", check, { capture: true, passive: true })
  check()
})
onBeforeUnmount(() => {
  window.removeEventListener("scroll", check, { capture: true })
  document.documentElement.classList.remove("mx-hero-page", "mx-pinned")
})
</script>
<template>
  <header ref="hero" class="mx-hero" :class="{ 'mx-hero--short': short }">
    <div class="mx-hero__row">
      <button v-if="back" type="button" class="mx-iconbtn" aria-label="Quay lại" @click="goBack"><ChevronLeft :size="22" :stroke-width="2.3" /></button>
      <h1>{{ title }}</h1>
      <slot name="right" />
    </div>
    <p v-if="sub" class="mx-hero__sub">{{ sub }}</p>
    <slot />
  </header>
  <Teleport to="body">
    <div class="mx-bar" :hidden="!pinned">
      <button v-if="back" type="button" class="mx-iconbtn" aria-label="Quay lại" @click="goBack"><ChevronLeft :size="22" :stroke-width="2.3" /></button>
      <h1>{{ title }}</h1>
      <slot name="right" />
    </div>
  </Teleport>
</template>
