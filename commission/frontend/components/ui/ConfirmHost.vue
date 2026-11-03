<script setup lang="ts">
import { AlertTriangle, Banknote, HelpCircle, KeyRound, Lock, LockOpen, Plus, RotateCcw, Send, Trash2 } from "lucide-vue-next"
import type { Component } from "vue"
import { DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from "reka-ui"
import { answerConfirm, confirmState, type ConfirmKind } from "~/composables/useConfirm"

// The app's confirm / prompt dialog (composables/useConfirm.ts): an icon and colour per kind of action.
const looks: Record<ConfirmKind, { icon: Component; tone: string; ok: string }> = {
  delete: { icon: Trash2, tone: "red", ok: "Xóa" },
  danger: { icon: AlertTriangle, tone: "red", ok: "Tiếp tục" },
  warning: { icon: AlertTriangle, tone: "amber", ok: "Tiếp tục" },
  create: { icon: Plus, tone: "violet", ok: "Tạo" },
  send: { icon: Send, tone: "violet", ok: "Gửi" },
  lock: { icon: Lock, tone: "amber", ok: "Khóa" },
  unlock: { icon: LockOpen, tone: "green", ok: "Mở khóa" },
  key: { icon: KeyRound, tone: "violet", ok: "Tạo key mới" },
  money: { icon: Banknote, tone: "green", ok: "Chuyển" },
  undo: { icon: RotateCcw, tone: "amber", ok: "Đồng ý" },
  info: { icon: HelpCircle, tone: "violet", ok: "Đồng ý" },
}
const ask = computed(() => confirmState.ask)
const look = computed(() => looks[ask.value?.kind ?? "info"])
const missing = computed(() => Boolean(ask.value?.input?.required && !confirmState.value.trim()))
function ok() {
  if (!missing.value) answerConfirm(true)
}
</script>
<template>
  <DialogRoot :open="Boolean(ask)" @update:open="(v) => { if (!v) answerConfirm(false) }">
    <DialogPortal>
      <DialogOverlay class="nova-modal__backdrop" />
      <DialogContent v-if="ask" class="cfm" :class="`cfm--${look.tone}`" @open-auto-focus.prevent>
        <span class="cfm__icon"><component :is="look.icon" :size="24" /></span>
        <DialogTitle class="cfm__title">{{ ask.title }}</DialogTitle>
        <DialogDescription v-if="ask.body" class="cfm__body">{{ ask.body }}</DialogDescription>
        <label v-if="ask.input" class="cfm__field">
          <span>{{ ask.input.label }}{{ ask.input.required ? " *" : "" }}</span>
          <span v-if="ask.input.choices?.length" class="cfm__choices">
            <button v-for="c in ask.input.choices" :key="c" type="button" :aria-pressed="confirmState.value === c" @click.prevent="confirmState.value = c">{{ c }}</button>
          </span>
          <textarea v-if="ask.input.multiline" v-model="confirmState.value" rows="3" :placeholder="ask.input.placeholder" autofocus />
          <input v-else v-model="confirmState.value" :placeholder="ask.input.placeholder" autofocus @keydown.enter.prevent="ok" />
        </label>
        <div class="cfm__acts">
          <button type="button" class="cfm__btn" @click="answerConfirm(false)">{{ ask.cancel || "Hủy" }}</button>
          <button type="button" class="cfm__btn cfm__btn--ok" :disabled="missing" autofocus @click="ok">{{ ask.ok || look.ok }}</button>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
<style>
.cfm { position: fixed; left: 50%; top: 50%; z-index: 1000; transform: translate(-50%, -50%); display: grid; justify-items: center; gap: 10px; width: min(420px, calc(100vw - 32px)); padding: 26px 24px 20px; border-radius: 22px; background: var(--hub-card, var(--color-neutral-primary, #fff)); color: var(--hub-text, #1c1630); box-shadow: 0 24px 60px -20px rgba(20, 12, 60, .45); text-align: center; outline: none; }
.cfm__icon { display: grid; place-items: center; width: 56px; height: 56px; border-radius: 18px; color: var(--cfm-c); background: color-mix(in srgb, var(--cfm-c) 13%, transparent); }
.cfm--red { --cfm-c: #dc2626; }
.cfm--amber { --cfm-c: #d97706; }
.cfm--green { --cfm-c: #059669; }
.cfm--violet { --cfm-c: var(--hub-accent, #6d4aff); }
.cfm__title { margin: 4px 0 0; font-size: 1.08rem; font-weight: 750; line-height: 1.35; color: var(--hub-text, var(--color-body, #1f1640)) !important; }
.cfm__body { margin: 0; font-size: .9rem; line-height: 1.55; color: var(--hub-muted, var(--color-body-subtle)); white-space: pre-line; }
.cfm__field { display: grid; gap: 6px; width: 100%; margin-top: 4px; text-align: left; font-size: .8rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.cfm__field input, .cfm__field textarea { width: 100%; padding: 10px 12px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: var(--hub-text, inherit); font: inherit; font-size: .92rem; font-weight: 400; }
.cfm__field input { height: 42px; }
.cfm__choices { display: flex; flex-wrap: wrap; gap: 6px; }
.cfm__choices button { min-height: 32px; padding: 0 12px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: var(--hub-text, inherit); font: inherit; font-size: .84rem; font-weight: 500; cursor: pointer; }
.cfm__choices button[aria-pressed="true"] { background: var(--hub-accent, #6d4aff) !important; border-color: transparent; color: #fff !important; }
.cfm__acts { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; width: 100%; margin-top: 10px; }
.cfm__btn { height: 44px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .92rem; font-weight: 650; cursor: pointer; }
.cfm__btn:hover { background: color-mix(in srgb, currentColor 5%, transparent); }
.cfm__btn--ok { border-color: transparent; background: var(--cfm-c); color: #fff; }
.cfm__btn--ok:hover { background: color-mix(in srgb, var(--cfm-c) 88%, #000); }
.cfm__btn--ok:disabled { opacity: .45; cursor: not-allowed; }
</style>
