<script setup lang="ts">
const look = useAppearance()
const mine = useLook()
const ui = computed(() => mine.value?.ui_system || "astra")
</script>

<template>
  <div v-if="ui === 'bento'" class="compose compose-bento" data-ui="bento">
    <section class="compose-bento__wide">
      <slot name="head" />
      <slot name="primary" />
    </section>
    <aside class="compose-bento__side">
      <slot name="secondary" />
    </aside>
    <section class="compose-bento__full">
      <slot name="extra" />
    </section>
  </div>

  <div v-else-if="ui === 'executive'" class="compose compose-exec" data-ui="executive">
    <header class="compose-exec__bar">
      <slot name="head" />
    </header>
    <div class="compose-exec__metrics">
      <slot name="primary" />
    </div>
    <div class="compose-exec__body">
      <slot name="secondary" />
      <slot name="extra" />
    </div>
  </div>

  <div v-else-if="ui === 'charm'" class="compose compose-charm" data-ui="charm">
    <div class="compose-charm__hero">
      <slot name="head" />
    </div>
    <div class="compose-charm__cards">
      <slot name="primary" />
    </div>
    <div class="compose-charm__cards">
      <slot name="secondary" />
    </div>
    <div class="compose-charm__cards">
      <slot name="extra" />
    </div>
  </div>

  <article v-else-if="ui === 'perspective'" class="compose compose-edit" data-ui="perspective">
    <header class="compose-edit__title">
      <slot name="head" />
    </header>
    <div class="compose-edit__flow">
      <slot name="primary" />
      <slot name="secondary" />
      <slot name="extra" />
    </div>
  </article>

  <div v-else class="compose compose-astra" data-ui="astra">
    <slot name="head" />
    <slot name="primary" />
    <slot name="secondary" />
    <slot name="extra" />
  </div>
</template>

<style>
.compose { display: grid; gap: 16px; }
.compose-bento { grid-template-columns: 1.7fr 1fr; }
.compose-bento__wide { grid-column: 1; display: grid; gap: 12px; }
.compose-bento__side { grid-column: 2; display: grid; gap: 12px; align-content: start; }
.compose-bento__full { grid-column: 1 / -1; display: grid; gap: 12px; }
.compose-exec__bar { border-bottom: 2px solid var(--hub-accent, currentColor); padding-bottom: 8px; }
.compose-exec__metrics { display: grid; }
.compose-exec__body { display: grid; grid-template-columns: 1.2fr 0.8fr; gap: 12px; }
.compose-charm { gap: 20px; }
.compose-charm__hero, .compose-charm__cards { border-radius: 28px; }
.compose-edit { max-width: 46rem; border-left: 4px solid var(--hub-accent, currentColor); padding-left: 20px; display: grid; gap: 20px; }
.compose-edit__flow { display: grid; gap: 20px; }
@media (max-width: 1024px) {
  .compose-bento, .compose-exec__body { grid-template-columns: 1fr; }
  .compose-bento__wide, .compose-bento__side, .compose-bento__full { grid-column: auto; }
}
</style>
