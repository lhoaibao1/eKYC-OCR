<script setup lang="ts">
// The 3RDHub mark drawn in the Aurora gradient (design "VIP Aurora", 2026-10-24).
const props = withDefaults(defineProps<{ width?: number; glow?: number }>(), { width: 40, glow: 0 })
const id = `aul${Math.random().toString(36).slice(2, 8)}`
</script>
<template>
  <span class="au-logo" :style="{ width: `${props.width}px`, filter: props.glow ? `drop-shadow(0 0 ${props.glow}px rgba(124,92,255,.75))` : undefined }">
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="50 220 904 570" role="img" aria-label="3RDHub">
      <defs><linearGradient :id="id" gradientUnits="userSpaceOnUse" x1="80" y1="250" x2="945" y2="760"><stop offset="0" stop-color="#8B6CFF" /><stop offset=".5" stop-color="#22D3EE" /><stop offset="1" stop-color="#FF5CAA" /></linearGradient></defs>
      <g fill="none" :stroke="`url(#${id})`" stroke-linecap="round" stroke-linejoin="round">
        <path d="M512 253C690 253 790 262 842 288C905 320 937 390 937 470C937 560 905 650 870 705C840 745 760 754 512 754C264 754 184 745 154 705C119 650 87 560 87 470C87 390 119 320 182 288C234 262 334 253 512 253Z" stroke-width="26" />
        <path d="M512 315C670 315 770 322 810 340C855 362 868 410 868 470C868 560 850 630 815 665C785 695 700 699 512 699C324 699 239 695 209 665C174 630 156 560 156 470C156 410 169 362 214 340C254 322 354 315 512 315Z" stroke-width="15" opacity="0.85" />
        <rect x="302" y="431" width="89" height="174" rx="44.5" :fill="`url(#${id})`" stroke="none" />
        <path d="M586 558C592 516 626 497 664 497C704 497 735 520 743 558" stroke-width="36" />
      </g>
    </svg>
  </span>
</template>
<style>
.au-logo { display: block; }
.au-logo svg { display: block; width: 100%; height: auto; }
</style>
