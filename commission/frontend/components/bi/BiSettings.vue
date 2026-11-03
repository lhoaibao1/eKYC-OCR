<script setup lang="ts">
import { KeyRound, Info, Palette, SlidersHorizontal } from "lucide-vue-next"
import BiAccount from "./BiAccount.vue"
import BiAppearance from "./BiAppearance.vue"
import BiFinanceSettings from "./BiFinanceSettings.vue"
import BiVersion from "./BiVersion.vue"

// One Cài đặt page for the Đối soát app, opened from the gear in the top bar like Power BI (owner, 2026-11-01: "ô cài
// đặt của t đâu?"): Bảo mật & đăng nhập (passkey, password), Giao diện, Lệnh chi & UNC, Phiên bản — tab in ?muc=.
const props = defineProps<{ canAppearance: boolean; canOrders: boolean }>()
const route = useRoute(), router = useRouter()
const TABS = computed(() => [
  { key: "bao-mat", label: "Bảo mật & đăng nhập", icon: KeyRound },
  ...(props.canAppearance ? [{ key: "giao-dien", label: "Giao diện", icon: Palette }] : []),
  ...(props.canOrders ? [{ key: "lenh-chi", label: "Lệnh chi & UNC", icon: SlidersHorizontal }] : []),
  { key: "phien-ban", label: "Phiên bản", icon: Info },
])
const tab = computed(() => (TABS.value.some((t) => t.key === route.query.muc) ? String(route.query.muc) : "bao-mat"))
const pick = (k: string) => router.replace({ query: { ...route.query, muc: k } })
</script>

<template>
  <div class="bi-page bi-settings">
    <section class="v">
      <header class="v-h"><h4>Cài đặt</h4></header>
      <nav class="bi-settings__tabs" aria-label="Mục cài đặt">
        <button v-for="t in TABS" :key="t.key" type="button" :class="{ 'is-on': tab === t.key }" @click="pick(t.key)"><component :is="t.icon" :size="15" />{{ t.label }}</button>
      </nav>
    </section>
    <BiAccount v-if="tab === 'bao-mat'" />
    <BiAppearance v-else-if="tab === 'giao-dien'" />
    <BiFinanceSettings v-else-if="tab === 'lenh-chi'" />
    <BiVersion v-else />
  </div>
</template>

<style scoped>
.bi-settings { display: grid; gap: 12px; align-content: start; }
.bi-settings__tabs { display: flex; gap: 4px; margin-top: 8px; border-bottom: 1px solid #E1DFDD; }
.bi-settings__tabs button { display: inline-flex; align-items: center; gap: 6px; padding: 8px 14px; border: 0; border-bottom: 3px solid transparent; background: transparent; color: #605E5C; font: inherit; cursor: pointer; }
.bi-settings__tabs button:hover { background: #F3F2F1; }
.bi-settings__tabs button.is-on { border-bottom-color: #F2C811; color: #252423; font-weight: 600; }
</style>
