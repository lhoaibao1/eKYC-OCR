<script setup lang="ts">
const stage = useStageStore()
</script>
<template>
  <Transition name="stage">
    <div v-if="stage.scene" class="stage" :class="{ 'stage--blocking': stage.scene.blocking, 'stage--bare': stage.scene.bare }" role="status" aria-live="polite">
      <div class="stage__card" @click="!stage.scene.blocking && stage.hide()">
        <Transition name="stage-swap" mode="out-in">
          <Mascot :key="stage.scene.mood" :mood="stage.scene.mood" :size="230" />
        </Transition>
        <p class="stage__title">{{ stage.scene.title }}</p>
        <p v-if="stage.scene.text" class="stage__text">{{ stage.scene.text }}</p>
      </div>
    </div>
  </Transition>
</template>
<style scoped>
/* No card and no backdrop behind the robot: it stands on its own over a soft dim of the page (loading: no dim at all). */
.stage { position: fixed; inset: 0; z-index: 700; display: grid; place-items: center; padding: 16px; pointer-events: none; background: radial-gradient(circle at 50% 50%, rgba(10, 8, 30, .55), rgba(10, 8, 30, .38) 55%, rgba(10, 8, 30, .22)); }
.stage--blocking { pointer-events: auto; }
.stage--bare { background: none; }
.stage--bare .stage__card { pointer-events: none; color: var(--hub-text, var(--color-body)); }
.stage--bare .stage__title, .stage--bare .stage__text { text-shadow: none; }
.stage--bare .stage__text { color: var(--hub-muted, var(--color-body-subtle)); }
.stage--bare.stage-leave-active, .stage--bare.stage-leave-active .stage__card { transition-duration: .12s; }
.stage__card { pointer-events: auto; cursor: pointer; display: grid; justify-items: center; gap: 4px; max-width: min(460px, 100%); text-align: center; color: #fff; }
.stage--blocking .stage__card { cursor: default; }
.stage__title { margin: 6px 0 0; font-size: 1.3rem; font-weight: 700; text-shadow: 0 2px 12px rgba(0, 0, 0, .45); }
.stage__text { margin: 0; font-size: .95rem; color: rgba(255, 255, 255, .82); text-shadow: 0 1px 8px rgba(0, 0, 0, .45); }
.stage-enter-active { transition: opacity .25s ease; }
.stage-enter-active .stage__card { transition: transform .45s cubic-bezier(.2, 1.35, .4, 1); }
.stage-leave-active { transition: opacity .3s ease; }
.stage-leave-active .stage__card { transition: transform .3s ease-in; }
.stage-enter-from, .stage-leave-to { opacity: 0; }
.stage-enter-from .stage__card { transform: scale(.7) translateY(20px); }
.stage-leave-to .stage__card { transform: scale(.9) translateY(-10px); }
.stage-swap-enter-active, .stage-swap-leave-active { transition: opacity .18s ease, transform .18s ease; }
.stage-swap-enter-from { opacity: 0; transform: scale(.85); }
.stage-swap-leave-to { opacity: 0; transform: scale(1.08); }
@media (prefers-reduced-motion: reduce) {
  .stage-enter-active, .stage-leave-active, .stage-enter-active .stage__card, .stage-leave-active .stage__card { transition: opacity .15s ease; }
  .stage-enter-from .stage__card, .stage-leave-to .stage__card { transform: none; }
}
</style>
