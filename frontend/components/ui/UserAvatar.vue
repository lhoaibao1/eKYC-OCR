<script setup lang="ts">
// A person's avatar: their own photo when they uploaded one, otherwise the 3RDVN mascot on a soft tinted disc (the
// tint comes from the name, so people are told apart at a glance). Also falls back to the mascot if the photo fails.
const props = withDefaults(defineProps<{ src?: string | null; name?: string; size?: number }>(), { src: "", name: "", size: 36 })
const broken = ref(false)
watch(() => props.src, () => (broken.value = false))
const hue = computed(() => {
  let h = 0
  for (const c of props.name || "?") h = (h * 31 + c.charCodeAt(0)) % 360
  return h
})
const photo = computed(() => (props.src && !broken.value ? props.src : ""))
</script>
<template>
  <span class="uav" :style="{ width: `${size}px`, height: `${size}px`, '--uav-h': hue }" :title="name || undefined">
    <img v-if="photo" :src="photo" :alt="name" class="uav__photo" loading="lazy" decoding="async" @error="broken = true" />
    <img v-else src="/mascot/wink.png?v=2" alt="" class="uav__mascot" draggable="false" />
  </span>
</template>
<style scoped>
.uav { position: relative; flex: none; display: inline-grid; place-items: center; overflow: hidden; border-radius: 50%; background: hsl(var(--uav-h) 70% 92%); box-shadow: inset 0 0 0 1px rgba(15, 23, 51, .08); }
html[data-mode="dark"] .uav { background: hsl(var(--uav-h) 35% 24%); box-shadow: inset 0 0 0 1px rgba(255, 255, 255, .12); }
.uav__photo { width: 100%; height: 100%; object-fit: cover; }
.uav__mascot { width: 88%; height: 88%; object-fit: contain; margin-top: 6%; }
</style>
