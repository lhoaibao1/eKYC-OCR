<script setup lang="ts">
// Fit a picture into the banner frame before it is uploaded (owner, 2026-09-30): the frame has the shape set in
// banner settings; drag the picture to move it, zoom with the slider or the mouse wheel. The picture always covers
// the whole frame (no empty band). "Xong" renders exactly the framed part at the upload width.
import { Move, ZoomIn, ZoomOut } from "lucide-vue-next"

// Output: the framed part at the picture's own resolution, up to 3840 px wide (sharp on 2× screens), never upscaled.
const props = withDefaults(defineProps<{ src: string; ratio: number; maxWidth?: number; busy?: boolean }>(), { maxWidth: 3840, busy: false })
const emit = defineEmits<{ done: [file: Blob]; cancel: [] }>()

const frame = ref<HTMLDivElement | null>(null)
const img = ref<HTMLImageElement | null>(null)
const natural = reactive({ w: 0, h: 0 })
const box = reactive({ w: 0, h: 0 })
const zoom = ref(1) // 1 = the picture just covers the frame
const pos = reactive({ x: 0, y: 0 }) // top-left of the picture inside the frame, px

const cover = computed(() => (natural.w && box.w ? Math.max(box.w / natural.w, box.h / natural.h) : 1))
const scale = computed(() => cover.value * zoom.value)
const shown = computed(() => ({ w: natural.w * scale.value, h: natural.h * scale.value }))

function clamp() {
  pos.x = Math.min(0, Math.max(box.w - shown.value.w, pos.x))
  pos.y = Math.min(0, Math.max(box.h - shown.value.h, pos.y))
}
function center() {
  pos.x = (box.w - shown.value.w) / 2
  pos.y = (box.h - shown.value.h) / 2
  clamp()
}
function measure() {
  const el = frame.value
  if (!el) return
  const r = el.getBoundingClientRect()
  const before = { w: box.w, h: box.h }
  box.w = r.width
  box.h = r.height
  if (before.w && before.w !== box.w) {
    const k = box.w / before.w // keep the same part in view when the frame is resized
    pos.x *= k
    pos.y *= k
  }
  clamp()
}
function onLoad() {
  natural.w = img.value!.naturalWidth
  natural.h = img.value!.naturalHeight
  zoom.value = 1
  measure()
  center()
}
let ro: ResizeObserver | null = null
onMounted(() => {
  ro = new ResizeObserver(measure)
  if (frame.value) ro.observe(frame.value)
})
onBeforeUnmount(() => ro?.disconnect())
watch(() => props.ratio, () => nextTick(() => { measure(); center() }))

// Zoom around a point of the frame (the middle, or where the wheel is).
function setZoom(next: number, cx = box.w / 2, cy = box.h / 2) {
  const z = Math.min(4, Math.max(1, next))
  const k = z / zoom.value
  pos.x = cx - (cx - pos.x) * k
  pos.y = cy - (cy - pos.y) * k
  zoom.value = z
  clamp()
}
function onWheel(e: WheelEvent) {
  const r = frame.value!.getBoundingClientRect()
  setZoom(zoom.value * (e.deltaY < 0 ? 1.08 : 1 / 1.08), e.clientX - r.left, e.clientY - r.top)
}
let drag: { id: number; x: number; y: number; px: number; py: number } | null = null
function down(e: PointerEvent) {
  drag = { id: e.pointerId, x: e.clientX, y: e.clientY, px: pos.x, py: pos.y }
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
}
function move(e: PointerEvent) {
  if (!drag || drag.id !== e.pointerId) return
  pos.x = drag.px + e.clientX - drag.x
  pos.y = drag.py + e.clientY - drag.y
  clamp()
}
function up() {
  drag = null
}
function nudge(dx: number, dy: number) {
  pos.x += dx
  pos.y += dy
  clamp()
}

async function finish() {
  const s = scale.value
  const outW = outWidth.value
  const outH = Math.round(outW / props.ratio)
  const canvas = document.createElement("canvas")
  canvas.width = outW
  canvas.height = outH
  const ctx = canvas.getContext("2d")!
  ctx.fillStyle = "#fff"
  ctx.fillRect(0, 0, outW, outH)
  ctx.imageSmoothingQuality = "high"
  ctx.drawImage(img.value!, -pos.x / s, -pos.y / s, box.w / s, box.h / s, 0, 0, outW, outH)
  const blob = await new Promise<Blob | null>((r) => canvas.toBlob(r, "image/jpeg", 0.95))
  if (blob) emit("done", blob)
}
// Source pixels inside the frame; the output keeps them 1:1 (capped), so nothing is blown up.
const outWidth = computed(() => Math.max(320, Math.min(props.maxWidth, Math.round(box.w / (scale.value || 1)))))
const outSize = computed(() => `${outWidth.value} × ${Math.round(outWidth.value / props.ratio)} px`)
const tooSmall = computed(() => natural.w > 0 && outWidth.value < 2400)
</script>
<template>
  <div class="bc">
    <div
      ref="frame"
      class="bc__frame"
      :style="{ aspectRatio: String(ratio) }"
      tabindex="0"
      aria-label="Khung banner: kéo để di chuyển ảnh, lăn chuột để phóng to"
      @wheel.prevent="onWheel"
      @pointerdown="down"
      @pointermove="move"
      @pointerup="up"
      @pointercancel="up"
      @keydown.left.prevent="nudge(10, 0)"
      @keydown.right.prevent="nudge(-10, 0)"
      @keydown.up.prevent="nudge(0, 10)"
      @keydown.down.prevent="nudge(0, -10)"
    >
      <img ref="img" :src="src" alt="" draggable="false" crossorigin="anonymous" :style="{ width: `${shown.w}px`, height: `${shown.h}px`, transform: `translate(${pos.x}px, ${pos.y}px)` }" @load="onLoad" />
      <span class="bc__hint"><Move :size="14" /> Kéo để căn · lăn chuột để phóng to</span>
    </div>
    <div class="bc__bar">
      <button type="button" aria-label="Thu nhỏ" @click="setZoom(zoom / 1.15)"><ZoomOut :size="16" /></button>
      <input :value="zoom" type="range" min="1" max="4" step="0.01" aria-label="Phóng to" @input="setZoom(Number(($event.target as HTMLInputElement).value))" />
      <button type="button" aria-label="Phóng to" @click="setZoom(zoom * 1.15)"><ZoomIn :size="16" /></button>
      <button type="button" class="bc__text" @click="zoom = 1; center()">Vừa khung</button>
    </div>
    <p class="bc__note">Ảnh xuất ra {{ outSize }}.<template v-if="tooSmall"> Phần ảnh trong khung chỉ rộng {{ outWidth }} px — trên màn hình lớn/Retina sẽ hơi mờ. Dùng ảnh gốc rộng ≥ 2400 px (tốt nhất 3840 px) hoặc thu nhỏ bớt.</template></p>
    <div class="bc__actions">
      <Button type="button" variant="outline" :disabled="busy" @click="emit('cancel')">Hủy</Button>
      <Button type="button" :disabled="busy || !natural.w" @click="finish">{{ busy ? "Đang tải lên…" : "Xong, dùng ảnh này" }}</Button>
    </div>
  </div>
</template>
<style scoped>
.bc { display: grid; gap: 10px; }
.bc__frame { position: relative; width: 100%; overflow: hidden; border-radius: 12px; background: repeating-conic-gradient(#eee 0 25%, #fff 0 50%) 0 0 / 16px 16px; cursor: grab; touch-action: none; outline: 2px solid var(--hub-accent, #6d4aff); outline-offset: 2px; }
.bc__frame:active { cursor: grabbing; }
.bc__frame img { position: absolute; top: 0; left: 0; max-width: none; user-select: none; pointer-events: none; }
.bc__hint { position: absolute; left: 10px; bottom: 10px; display: inline-flex; align-items: center; gap: 6px; padding: 4px 10px; border-radius: 999px; background: rgba(0, 0, 0, .55); color: #fff; font-size: .76rem; pointer-events: none; }
.bc__hint :deep(svg) { display: inline-block !important; }
.bc__bar { display: flex; align-items: center; gap: 8px; }
.bc__bar input { flex: 1; accent-color: var(--hub-accent, #6d4aff); }
.bc__bar button { display: inline-grid; place-items: center; min-width: 32px; height: 32px; padding: 0 10px; border: 1px solid var(--color-border-default); border-radius: 8px; background: transparent; color: inherit; font: inherit; font-size: .84rem; cursor: pointer; }
.bc__note { margin: 0; font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle)); }
.bc__actions { display: flex; justify-content: flex-end; gap: 8px; }
</style>
