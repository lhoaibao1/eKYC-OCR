<script setup lang="ts">
import { navIcon, navIcons } from "~/lib/navIcons"

const model = defineModel<string>({ default: "" })
const props = withDefaults(defineProps<{ fallback?: string; disabled?: boolean; label?: string }>(), { fallback: "folder", disabled: false, label: "Đổi icon" })
const open = ref(false)
const root = ref<HTMLElement | null>(null)
const current = computed(() => navIcon(model.value || props.fallback))
function pick(key: string) {
  model.value = key
  open.value = false
}
function onDoc(e: MouseEvent) {
  if (open.value && root.value && !root.value.contains(e.target as Node)) open.value = false
}
onMounted(() => document.addEventListener("mousedown", onDoc))
onBeforeUnmount(() => document.removeEventListener("mousedown", onDoc))
</script>
<template>
  <div ref="root" class="icon-picker">
    <button type="button" class="icon-picker__btn" :aria-label="label" :aria-expanded="open" :disabled="disabled" @click="open = !open">
      <component :is="current" :size="18" />
    </button>
    <div v-if="open" class="icon-picker__grid" role="listbox" :aria-label="label" @keydown.esc="open = false">
      <button
        v-for="ic in navIcons"
        :key="ic.key"
        type="button"
        role="option"
        :title="ic.label"
        :aria-selected="(model || fallback) === ic.key"
        @click="pick(ic.key)"
      >
        <component :is="ic.icon" :size="18" />
      </button>
    </div>
  </div>
</template>
<style scoped>
.icon-picker { position: relative; }
.icon-picker__btn { display: grid; place-items: center; width: 38px; height: 38px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 10px; background: var(--hub-card, var(--color-neutral-primary)); color: inherit; cursor: pointer; transition: border-color .15s ease; }
.icon-picker__btn:hover:not(:disabled), .icon-picker__btn[aria-expanded="true"] { border-color: var(--hub-accent, var(--color-brand)); }
.icon-picker__btn:disabled { opacity: .5; cursor: not-allowed; }
.icon-picker__grid {
  position: absolute; top: calc(100% + 6px); left: 0; z-index: 30; display: grid; grid-template-columns: repeat(8, 36px); gap: 4px; padding: 8px;
  border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 12px; background: var(--hub-card, var(--color-neutral-primary, #fff));
  box-shadow: 0 14px 30px rgba(15, 10, 40, .16); animation: hub-pop-in .14s ease;
}
.icon-picker__grid button { display: grid; place-items: center; width: 36px; height: 36px; border: 0; border-radius: 8px; background: transparent; color: inherit; cursor: pointer; }
.icon-picker__grid button:hover { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); }
.icon-picker__grid button[aria-selected="true"] { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 22%, transparent); color: var(--hub-accent, var(--color-brand)); }
</style>
