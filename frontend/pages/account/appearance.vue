<script setup lang="ts">
import { saveUIPref, uiSystems, useAppearance } from "~/composables/useAppearance"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// A person's own look: interface style and light/dark, for them only. No permission needed.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const session = useSessionStore()
const look = useAppearance()
const busy = ref(false)
const defaults = computed(() => ({ ui: look.data.value?.data.ui_system || "astra", mode: look.data.value?.data.color_mode || "dark" }))
// Phone (concept M9, 2026-10-11): light / dark; the five styles are computer layouts, so they are chosen for the
// computer (the phone always uses the phone layout).
const phone = usePhone()
const mode = computed(() => session.uiPref.color_mode || defaults.value.mode)
async function choose(patch: { ui_system?: string; color_mode?: string }) {
  busy.value = true
  try {
    await saveUIPref(patch)
    toast({ tone: "success", title: patch.ui_system === "" ? "Đã dùng lại giao diện mặc định" : "Đã đổi giao diện của bạn" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div v-if="phone" class="mx-page">
    <MxHero title="Giao diện của tôi" sub="Chỉ áp dụng cho bạn" fallback="/account" />
    <div class="mx-body">
      <section class="mx-card ap-card">
        <b>Sáng / tối</b>
        <div class="ap-seg">
          <button type="button" :aria-pressed="mode === 'light'" :disabled="busy" @click="choose({ color_mode: 'light' })">Sáng</button>
          <button type="button" :aria-pressed="mode === 'dark'" :disabled="busy" @click="choose({ color_mode: 'dark' })">Tối</button>
        </div>
      </section>
      <section class="mx-card ap-card">
        <b>Kiểu giao diện trên máy tính</b>
        <small>Điện thoại luôn dùng bố cục điện thoại; kiểu này áp dụng khi bạn mở trên máy tính.</small>
        <button type="button" class="mx-row ap-opt" :disabled="busy" @click="choose({ ui_system: '', color_mode: '' })">
          <span class="ap-radio" :class="{ on: !session.uiPref.ui_system }" /><span class="mx-row__main"><b>Mặc định của đơn vị</b><small>{{ uiSystems.find((u) => u.id === defaults.ui)?.name ?? defaults.ui }} · {{ defaults.mode === "dark" ? "tối" : "sáng" }}</small></span>
        </button>
        <button v-for="u in uiSystems" :key="u.id" type="button" class="mx-row ap-opt" :disabled="busy" @click="choose({ ui_system: u.id })">
          <span class="ap-radio" :class="{ on: session.uiPref.ui_system === u.id }" /><span class="mx-row__main"><b>{{ u.name }}</b><small>{{ u.note }}</small></span>
        </button>
      </section>
    </div>
  </div>
  <div v-else class="grid gap-4">
    <PageHeader eyebrow="Tài khoản" title="Giao diện của tôi" description="Chọn kiểu giao diện và sáng/tối cho riêng bạn. Người khác không bị ảnh hưởng." />
    <AccountNav />
    <ThemePicker :ui="session.uiPref.ui_system" :mode="session.uiPref.color_mode" :defaults="defaults" :busy="busy" @choose="choose" />
  </div>
</template>
<style scoped>
.ap-card { gap: 8px; }
.ap-card > b { font-size: 14px; color: var(--mx-text); }
.ap-card > small { font-size: 12px; color: var(--mx-muted); }
.ap-seg { display: grid; grid-template-columns: 1fr 1fr; gap: 6px; padding: 4px; border-radius: 14px; background: color-mix(in srgb, var(--mx-muted) 8%, transparent); }
.ap-seg button { height: 40px; border: 0; border-radius: 11px; background: transparent; color: var(--mx-muted); font: inherit; font-size: 14px; font-weight: 800; cursor: pointer; }
.ap-seg button[aria-pressed="true"] { background: var(--mx-grad); color: #fff; }
.ap-opt { padding: 11px 0; }
.ap-radio { width: 22px; height: 22px; flex-shrink: 0; border-radius: 50%; border: 2px solid var(--mx-line); display: grid; place-items: center; }
.ap-radio.on { border-color: var(--mx-violet); }
.ap-radio.on::after { content: ""; width: 10px; height: 10px; border-radius: 50%; background: var(--mx-violet); }
.ap-opt .mx-row__main small { white-space: normal; }
</style>
