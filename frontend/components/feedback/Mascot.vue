<script setup lang="ts">
// The 3RDVN robot. A mood plays the poses of one brand-kit GIF in turn, each held ~1.1 s with a short
// crossfade, while the robot bobs (hops when happy, wobbles when worried). Poses are 320 px palette PNGs of
// ~8 KB, cached for a year. With reduced motion the robot stops moving but still changes pose.
import { mascotPoses, type MascotMood } from "~/lib/mascot"

const props = withDefaults(defineProps<{ mood?: MascotMood; size?: number; step?: number }>(), { mood: "idle", size: 160, step: 1.1 })
const poses = computed(() => mascotPoses[props.mood])
const cycle = computed(() => props.step * poses.value.length)
const poseStyle = (i: number) =>
  poses.value.length < 2
    ? {}
    : { animationName: `mascot-show-${poses.value.length}`, animationDuration: `${cycle.value}s`, animationDelay: `${-(poses.value.length - i) * props.step}s` }
</script>
<template>
  <span class="mascot" :class="`mascot--${mood}`" :style="{ '--mascot-size': `${size}px` }" aria-hidden="true">
    <span class="mascot__body">
      <img v-for="(name, i) in poses" :key="`${mood}-${name}-${i}`" :src="`/mascot/${name}.png?v=2`" alt="" class="mascot__pose" :style="poseStyle(i)" decoding="async" draggable="false" />
    </span>
    <span class="mascot__shadow" />
  </span>
</template>
<style>
/* One pose visible per slice of the cycle (2 or 4 poses), with a ~6% crossfade at each change. */
@keyframes mascot-show-2 { 0% { opacity: 0; } 3%, 50% { opacity: 1; } 53%, 100% { opacity: 0; } }
@keyframes mascot-show-4 { 0% { opacity: 0; } 2%, 25% { opacity: 1; } 27%, 100% { opacity: 0; } }
</style>
<style scoped>
.mascot { position: relative; display: inline-grid; place-items: end center; width: var(--mascot-size); height: var(--mascot-size); flex: none; }
.mascot__body { position: relative; width: 100%; height: 100%; animation: mascot-bob 2.6s ease-in-out infinite; transform-origin: 50% 92%; }
.mascot__pose { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; user-select: none; pointer-events: none; animation-timing-function: linear; animation-iteration-count: infinite; }
.mascot__shadow { position: absolute; bottom: 3%; left: 50%; width: 44%; height: 5%; border-radius: 50%; background: rgba(1, 30, 108, .16); transform: translateX(-50%); animation: mascot-shadow 2.6s ease-in-out infinite; }
.mascot--success .mascot__body { animation: mascot-hop 1.1s cubic-bezier(.3, 0, .3, 1) infinite; }
.mascot--success .mascot__shadow { animation: mascot-shadow-hop 1.1s cubic-bezier(.3, 0, .3, 1) infinite; }
.mascot--error .mascot__body { animation: mascot-wobble 2.2s ease-in-out infinite; }
.mascot--hello .mascot__body, .mascot--bye .mascot__body { animation: mascot-sway 2.2s ease-in-out infinite; }
@keyframes mascot-bob { 0%, 100% { transform: translateY(0); } 50% { transform: translateY(-5%); } }
@keyframes mascot-shadow { 0%, 100% { transform: translateX(-50%) scaleX(1); opacity: 1; } 50% { transform: translateX(-50%) scaleX(.82); opacity: .6; } }
@keyframes mascot-hop { 0%, 100% { transform: translateY(0) scale(1, 1); } 12% { transform: translateY(0) scale(1.05, .94); } 40% { transform: translateY(-14%) scale(.97, 1.04); } 70% { transform: translateY(0) scale(1.03, .97); } }
@keyframes mascot-shadow-hop { 0%, 100% { transform: translateX(-50%) scaleX(1); opacity: 1; } 40% { transform: translateX(-50%) scaleX(.58); opacity: .4; } }
@keyframes mascot-wobble { 0%, 50%, 100% { transform: rotate(0); } 58% { transform: rotate(-5deg); } 68% { transform: rotate(4deg); } 78% { transform: rotate(-2.5deg); } 88% { transform: rotate(1deg); } }
@keyframes mascot-sway { 0%, 100% { transform: rotate(-3deg); } 50% { transform: rotate(3deg) translateY(-3%); } }
html[data-mode="dark"] .mascot__shadow { background: rgba(0, 0, 0, .55); }
/* the robot's white body glows a little on dark so its outline doesn't disappear into the navy */
html[data-mode="dark"] .mascot__pose { filter: drop-shadow(0 0 6px rgba(255, 255, 255, .18)); }
@media (prefers-reduced-motion: reduce) {
  .mascot__body, .mascot__shadow { animation: none !important; }
}
</style>
