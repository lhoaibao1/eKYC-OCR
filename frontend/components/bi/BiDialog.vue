<script setup lang="ts">
import { X } from "lucide-vue-next"

// One Power BI-style dialog for every "Tạo mới" of the Đối soát app (owner, 2026-11-01: "tạo đối soát này kia bấm tạo
// mới ra chọn kỳ này kia chứ, hộp thoại popup rõ ràng"): a title, what it does, the fields, the actions at the bottom.
// Esc or the backdrop closes it unless it is busy. Moved to the app's root (.bi): over the whole screen, and the
// app's own buttons and fields keep their look.
const props = defineProps<{ title: string; sub?: string; wide?: boolean; busy?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const close = () => { if (!props.busy) emit("close") }
// Esc closes only the top-most dialog (owner, 2026-11-07: the "Cột hiển thị" dialog opens over another dialog).
const me = Symbol("bi-dialog")
function onKey(e: KeyboardEvent) { if (e.key === "Escape" && openDialogs[openDialogs.length - 1] === me) close() }
onMounted(() => { openDialogs.push(me); window.addEventListener("keydown", onKey) })
onBeforeUnmount(() => {
  const at = openDialogs.indexOf(me)
  if (at >= 0) openDialogs.splice(at, 1)
  window.removeEventListener("keydown", onKey)
})
</script>

<script lang="ts">
// Module-level stack of open BiDialogs, newest last.
const openDialogs: symbol[] = []
</script>

<template>
  <Teleport to=".bi">
    <div class="bd" @mousedown.self="close">
      <section class="bd__card" :class="{ 'is-wide': wide }" role="dialog" aria-modal="true" :aria-label="title">
        <header class="bd__h"><div><h3>{{ title }}</h3><p v-if="sub">{{ sub }}</p></div><button type="button" class="bd__x" aria-label="Đóng" :disabled="busy" @click="close"><X :size="18" /></button></header>
        <div class="bd__body"><slot /></div>
        <footer v-if="$slots.actions" class="bd__f"><slot name="actions" /></footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.bd { position: fixed; inset: 0; z-index: 960; display: grid; place-items: center; padding: 16px; background: #00000040; font-family: "Segoe UI", -apple-system, Arial, sans-serif; animation: bd-fade .15s ease both; }
.bd__card { display: flex; flex-direction: column; width: min(560px, 100%); max-height: calc(100dvh - 48px); background: #fff; color: #252423; border-radius: 4px; box-shadow: 0 25.6px 57.6px #00000038, 0 4.8px 14.4px #0000002e; animation: bd-in .22s cubic-bezier(.2, .7, .2, 1) both; }
.bd__card.is-wide { width: min(1080px, 100%); }
.bd__h { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; padding: 20px 24px 8px; }
.bd__h h3 { margin: 0; font-size: 20px; font-weight: 600; color: #252423 !important; }
.bd__h p { margin: 6px 0 0; font-size: 13px; color: #605E5C; line-height: 1.5; }
.bd__x { display: grid; place-items: center; width: 32px; height: 32px; border: 0; border-radius: 2px; background: transparent; color: #605E5C; cursor: pointer; }
.bd__x:hover { background: #F3F2F1; }
.bd__body { padding: 8px 24px 16px; overflow: auto; }
.bd__f { display: flex; justify-content: flex-end; gap: 8px; padding: 14px 24px 20px; border-top: 1px solid #EDEBE9; }
@keyframes bd-fade { from { opacity: 0; } to { opacity: 1; } }
@keyframes bd-in { from { opacity: 0; transform: translateY(12px) scale(.98); } to { opacity: 1; transform: none; } }
</style>
