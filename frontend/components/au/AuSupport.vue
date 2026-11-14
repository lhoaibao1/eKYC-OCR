<script setup lang="ts">
import { Headset, Phone, X } from "lucide-vue-next"
import { ZALO_SUPPORT_GROUP } from "~/lib/support"
import { personInitials } from "~/lib/mx"

// Nút hỗ trợ (design "VIP Aurora", 2026-10-24): a round button on the screen edge. Tap opens the person's own AM and
// TeamLead (call / Zalo) and the support group; drag moves it, let go and it sticks to the nearer side. Before
// signing in (guest) only the shared channel shows. The place it was left is kept on this phone.
const props = defineProps<{ guest?: boolean }>()
const tenant = useTenantStore()
const me = computed(() => tenant.context?.me as (Record<string, string | number> | undefined))
const people = computed(() => {
  if (props.guest || !me.value) return []
  const out: { role: string; name: string; phone: string }[] = []
  if (me.value.am_name) out.push({ role: "AM phụ trách", name: String(me.value.am_name), phone: String(me.value.am_phone || "") })
  if (me.value.team_lead_name) out.push({ role: "TL quản lý", name: String(me.value.team_lead_name), phone: String(me.value.team_lead_phone || "") })
  return out
})
const digits = (p: string) => p.replace(/[^\d+]/g, "")
const zaloOf = (p: string) => `https://zalo.me/${digits(p).replace(/^\+?84/, "0")}`

const SZ = 52
const side = ref<"left" | "right">("right")
const y = ref(0)
const drag = ref<{ x: number; y: number } | null>(null)
const open = ref(false)
const vw = ref(390)
const vh = ref(844)
function measure() {
  vw.value = window.innerWidth
  vh.value = window.innerHeight
}
onMounted(() => {
  measure()
  try {
    const saved = JSON.parse(localStorage.getItem("hub_fab") || "null") as { side?: "left" | "right"; y?: number } | null
    if (saved?.side) side.value = saved.side
    y.value = saved?.y ?? Math.max(80, vh.value - 175)
  } catch {
    y.value = Math.max(80, vh.value - 175)
  }
  window.addEventListener("resize", measure)
})
onBeforeUnmount(() => window.removeEventListener("resize", measure))
const clampY = (v: number) => Math.max(70, Math.min(vh.value - 100 - SZ, v))
const pos = computed(() => drag.value ?? { x: side.value === "left" ? 10 : vw.value - SZ - 10, y: clampY(y.value) })

let start: { sx: number; sy: number; ox: number; oy: number; moved: boolean } | null = null
function down(e: PointerEvent) {
  start = { sx: e.clientX, sy: e.clientY, ox: pos.value.x, oy: pos.value.y, moved: false }
  try { (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId) } catch {}
}
function move(e: PointerEvent) {
  if (!start) return
  const dx = e.clientX - start.sx
  const dy = e.clientY - start.sy
  if (!start.moved && Math.abs(dx) + Math.abs(dy) < 6) return
  start.moved = true
  open.value = false
  drag.value = { x: Math.max(0, Math.min(vw.value - SZ, start.ox + dx)), y: clampY(start.oy + dy) }
}
function up() {
  const s = start
  start = null
  if (!s) return
  if (!s.moved) {
    open.value = !open.value
    return
  }
  const d = drag.value!
  side.value = d.x + SZ / 2 < vw.value / 2 ? "left" : "right"
  y.value = d.y
  drag.value = null
  try { localStorage.setItem("hub_fab", JSON.stringify({ side: side.value, y: y.value })) } catch {}
}
const panelStyle = computed(() => {
  const above = pos.value.y > vh.value / 2 - 80
  return {
    [side.value === "left" ? "left" : "right"]: "10px",
    ...(above ? { bottom: `${vh.value - pos.value.y + 10}px` } : { top: `${pos.value.y + SZ + 10}px` }),
  }
})
</script>

<template>
  <div class="au-support">
    <button v-if="open" type="button" class="au-fab__scrim" aria-label="Đóng hỗ trợ" tabindex="-1" @click="open = false" />
    <section v-if="open" class="au-fab__panel" role="dialog" aria-label="Hỗ trợ" :style="panelStyle">
      <button type="button" class="au-fab__x" aria-label="Đóng" @click="open = false"><X :size="20" /></button>
      <div v-if="guest" style="display: grid; gap: 4px"><b style="font-size: 16px">Hỗ trợ đăng nhập</b><span style="font-size: 13px; color: #5a6786">Cần hỗ trợ đăng nhập hay tạo tài khoản? Nhắn kênh chung của 3RDHub:</span></div>
      <b v-else style="font-size: 16px">Hỗ trợ</b>
      <div v-for="p in people" :key="p.role" class="au-fab__person">
        <div class="au-fab__who">
          <span class="au-fab__av">{{ personInitials(p.name) }}</span>
          <div style="display: grid; min-width: 0"><small>{{ p.role }}</small><b>{{ p.name }}</b><span v-if="p.phone">{{ p.phone }}</span></div>
        </div>
        <div v-if="p.phone" class="au-fab__acts">
          <a :href="`tel:${digits(p.phone)}`"><Phone :size="18" />Gọi</a>
          <a :href="zaloOf(p.phone)" target="_blank" rel="noopener">Nhắn Zalo</a>
        </div>
      </div>
      <a :href="ZALO_SUPPORT_GROUP" target="_blank" rel="noopener" class="au-fab__line" :class="{ 'au-fab__line--soft': guest }">
        <span class="au-fab__z">Z</span>
        <div><b>{{ guest ? "Zalo hỗ trợ chung" : "Group Zalo hỗ trợ" }}</b><small>{{ guest ? "3RDHub Vietnam" : "Hỏi đáp & cập nhật chiến dịch" }}</small></div>
      </a>
    </section>
    <button
      type="button"
      class="au-fab"
      :class="{ 'au-fab--drag': drag }"
      aria-label="Hỗ trợ"
      :style="{ left: `${pos.x}px`, top: `${pos.y}px` }"
      @pointerdown="down"
      @pointermove="move"
      @pointerup="up"
      @pointercancel="up"
      @keydown.enter.prevent="open = !open"
      @keydown.space.prevent="open = !open"
    >
      <Headset :size="26" />
    </button>
  </div>
</template>
