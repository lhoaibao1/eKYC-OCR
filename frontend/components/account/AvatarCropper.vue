<script setup lang="ts">
import { Minus, Plus, RotateCcw } from "lucide-vue-next"

// Chỉnh ảnh đại diện trước khi tải lên (owner, 2026-12-12: "k cho sửa kéo thả qq gì hết là ntn?"): kéo ảnh để chọn
// chỗ, thu phóng bằng thanh trượt / con lăn / hai ngón, ô tròn là phần sẽ hiện. "Lưu" cắt đúng ô đó thành ảnh vuông
// 512 px (JPEG) — server chỉ thu về 256 px, không cắt thêm.
const props = defineProps<{ file: File }>()
const emit = defineEmits<{ done: [blob: Blob]; cancel: [] }>()

const S = 280 // khung (px)
const img = ref<HTMLImageElement | null>(null)
const url = ref("")
const error = ref("")
const zoom = ref(1)
const x = ref(0)
const y = ref(0)
const base = computed(() => (img.value ? S / Math.min(img.value.naturalWidth, img.value.naturalHeight) : 1))
const k = computed(() => base.value * zoom.value)
const w = computed(() => (img.value?.naturalWidth || 0) * k.value)
const h = computed(() => (img.value?.naturalHeight || 0) * k.value)

function clamp() {
  x.value = Math.min(0, Math.max(S - w.value, x.value))
  y.value = Math.min(0, Math.max(S - h.value, y.value))
}
function center() {
  zoom.value = 1
  x.value = (S - w.value) / 2
  y.value = (S - h.value) / 2
}
// Thu phóng giữ nguyên điểm (cx, cy) của khung.
function setZoom(z: number, cx = S / 2, cy = S / 2) {
  const nz = Math.min(5, Math.max(1, z))
  const old = k.value
  const nk = base.value * nz
  x.value = cx - ((cx - x.value) / old) * nk
  y.value = cy - ((cy - y.value) / old) * nk
  zoom.value = nz
  clamp()
}

onMounted(() => {
  url.value = URL.createObjectURL(props.file)
  const el = new Image()
  el.onload = () => {
    if (el.naturalWidth < 16 || el.naturalHeight < 16) {
      error.value = "Ảnh quá nhỏ."
      return
    }
    img.value = el
    center()
  }
  el.onerror = () => {
    error.value = /hei[cf]/i.test(props.file.type + props.file.name)
      ? "Trình duyệt này không mở được ảnh HEIC. Hãy chọn ảnh JPG/PNG (hoặc dùng Safari)."
      : "Không đọc được file ảnh này."
  }
  el.src = url.value
})
onBeforeUnmount(() => url.value && URL.revokeObjectURL(url.value))

// Kéo (chuột / một ngón) và chụm hai ngón.
const pts = new Map<number, { x: number; y: number }>()
let pinch = 0
function down(e: PointerEvent) {
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  pts.set(e.pointerId, { x: e.clientX, y: e.clientY })
  pinch = 0
}
function move(e: PointerEvent) {
  const p = pts.get(e.pointerId)
  if (!p) return
  if (pts.size === 1) {
    x.value += e.clientX - p.x
    y.value += e.clientY - p.y
    clamp()
  } else if (pts.size === 2) {
    const [a, b] = [...pts.values()]
    const other = a === p ? b! : a!
    const d = Math.hypot(e.clientX - other.x, e.clientY - other.y)
    if (pinch) {
      const box = (e.currentTarget as HTMLElement).getBoundingClientRect()
      setZoom(zoom.value * (d / pinch), (e.clientX + other.x) / 2 - box.left, (e.clientY + other.y) / 2 - box.top)
    }
    pinch = d
  }
  pts.set(e.pointerId, { x: e.clientX, y: e.clientY })
}
function up(e: PointerEvent) {
  pts.delete(e.pointerId)
  pinch = 0
}
function wheel(e: WheelEvent) {
  const box = (e.currentTarget as HTMLElement).getBoundingClientRect()
  setZoom(zoom.value * (e.deltaY < 0 ? 1.1 : 1 / 1.1), e.clientX - box.left, e.clientY - box.top)
}
function key(e: KeyboardEvent) {
  const step = e.shiftKey ? 20 : 5
  const moves: Record<string, [number, number]> = { ArrowLeft: [step, 0], ArrowRight: [-step, 0], ArrowUp: [0, step], ArrowDown: [0, -step] }
  const m = moves[e.key]
  if (m) {
    e.preventDefault()
    x.value += m[0]
    y.value += m[1]
    clamp()
  } else if (e.key === "+" || e.key === "=") setZoom(zoom.value * 1.1)
  else if (e.key === "-") setZoom(zoom.value / 1.1)
}

async function save() {
  if (!img.value) return
  const out = 512
  const canvas = document.createElement("canvas")
  canvas.width = out
  canvas.height = out
  const ctx = canvas.getContext("2d")!
  ctx.fillStyle = "#fff"
  ctx.fillRect(0, 0, out, out)
  ctx.imageSmoothingQuality = "high"
  ctx.drawImage(img.value, -x.value / k.value, -y.value / k.value, S / k.value, S / k.value, 0, 0, out, out)
  const blob = await new Promise<Blob | null>((r) => canvas.toBlob(r, "image/jpeg", 0.9))
  if (!blob) {
    error.value = "Không tạo được ảnh."
    return
  }
  emit("done", blob)
}
</script>
<template>
  <div class="crop-backdrop" @click.self="emit('cancel')">
    <div class="crop nova-card" role="dialog" aria-label="Chỉnh ảnh đại diện">
      <h2>Chỉnh ảnh đại diện</h2>
      <p class="crop-hint">Kéo ảnh để chọn vị trí, thu phóng bằng thanh trượt hoặc con lăn chuột.</p>
      <p v-if="error" class="crop-error">{{ error }}</p>
      <div
        v-else
        class="crop-stage"
        :style="{ width: S + 'px', height: S + 'px' }"
        tabindex="0"
        @pointerdown="down"
        @pointermove="move"
        @pointerup="up"
        @pointercancel="up"
        @wheel.prevent="wheel"
        @keydown="key"
      >
        <img v-if="img" :src="url" alt="" draggable="false" :style="{ width: w + 'px', height: h + 'px', transform: `translate(${x}px, ${y}px)` }" />
        <div class="crop-ring" />
      </div>
      <div v-if="!error" class="crop-zoom">
        <button type="button" aria-label="Thu nhỏ" @click="setZoom(zoom / 1.15)"><Minus :size="16" /></button>
        <input type="range" min="1" max="5" step="0.01" :value="zoom" aria-label="Thu phóng" @input="setZoom(Number(($event.target as HTMLInputElement).value))" />
        <button type="button" aria-label="Phóng to" @click="setZoom(zoom * 1.15)"><Plus :size="16" /></button>
        <button type="button" aria-label="Về giữa" title="Về giữa" @click="center"><RotateCcw :size="15" /></button>
      </div>
      <div class="crop-actions">
        <Button type="button" variant="outline" @click="emit('cancel')">Hủy</Button>
        <Button type="button" :disabled="!img || !!error" @click="save">Lưu ảnh</Button>
      </div>
    </div>
  </div>
</template>
<style scoped>
.crop-backdrop { position: fixed; inset: 0; z-index: 80; display: grid; place-items: center; background: rgba(8, 12, 24, .55); padding: 16px; }
.crop { display: grid; gap: 12px; justify-items: center; width: min(360px, 100%); padding: 20px; }
.crop h2 { margin: 0; font-size: 1rem; font-weight: 600; justify-self: start; }
.crop-hint { margin: 0; font-size: .85rem; color: var(--hub-muted, var(--color-body-subtle)); justify-self: start; }
.crop-error { margin: 0; color: #dc2626; font-size: .9rem; }
.crop-stage { position: relative; overflow: hidden; border-radius: 12px; background: #111; cursor: grab; touch-action: none; user-select: none; outline: none; }
.crop-stage:active { cursor: grabbing; }
.crop-stage:focus-visible { box-shadow: 0 0 0 3px rgba(59, 130, 246, .5); }
.crop-stage img { position: absolute; left: 0; top: 0; max-width: none; transform-origin: 0 0; pointer-events: none; }
.crop-ring { position: absolute; inset: 0; border-radius: 50%; box-shadow: 0 0 0 999px rgba(0, 0, 0, .45); border: 2px solid rgba(255, 255, 255, .9); pointer-events: none; }
.crop-zoom { display: flex; align-items: center; gap: 8px; width: 100%; }
.crop-zoom input { flex: 1; }
.crop-zoom button { display: grid; place-items: center; width: 30px; height: 30px; border-radius: 8px; border: 1px solid var(--hub-border, #d4d4d8); background: transparent; color: inherit; cursor: pointer; }
.crop-actions { display: flex; gap: 8px; justify-self: end; }
</style>
