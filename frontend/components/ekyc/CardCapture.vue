<script setup lang="ts">
import { Camera, ImageUp, RotateCcw, Check, X } from "lucide-vue-next"

// One side of the ID card: photograph it with the back camera inside a card-shaped frame (the photo is cropped
// to the frame), or upload a photo already taken.
const props = defineProps<{ side: "front" | "back" }>()
const emit = defineEmits<{ done: [file: File] }>()
const mode = ref<"choose" | "camera" | "preview">("choose")
const error = ref("")
const video = ref<HTMLVideoElement | null>(null)
const frame = ref<HTMLDivElement | null>(null)
const shot = ref<{ file: File; url: string } | null>(null)
let stream: MediaStream | null = null

async function openCamera() {
  error.value = ""
  try {
    stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: { ideal: "environment" }, width: { ideal: 1920 }, height: { ideal: 1080 } }, audio: false })
    mode.value = "camera"
    document.body.style.overflow = "hidden" // the camera covers the page; it must not scroll behind it
    await nextTick()
    video.value!.srcObject = stream
    await video.value!.play()
  } catch (err) {
    stop()
    error.value = (err as { name?: string })?.name === "NotAllowedError"
      ? "Bạn chưa cho phép dùng camera. Cho phép trong cài đặt trình duyệt, hoặc tải ảnh lên."
      : "Không mở được camera. Hãy tải ảnh thẻ lên."
  }
}

// Crops the part of the video under the card frame (the video is shown with object-fit: cover).
function capture() {
  const v = video.value!, f = frame.value!
  const box = v.getBoundingClientRect(), fr = f.getBoundingClientRect()
  const scale = Math.max(box.width / v.videoWidth, box.height / v.videoHeight)
  const offX = (v.videoWidth * scale - box.width) / 2, offY = (v.videoHeight * scale - box.height) / 2
  const sx = (fr.left - box.left + offX) / scale, sy = (fr.top - box.top + offY) / scale
  const sw = fr.width / scale, sh = fr.height / scale
  const canvas = document.createElement("canvas")
  canvas.width = Math.round(sw)
  canvas.height = Math.round(sh)
  canvas.getContext("2d")!.drawImage(v, sx, sy, sw, sh, 0, 0, canvas.width, canvas.height)
  canvas.toBlob((blob) => {
    if (!blob) return
    stop()
    const file = new File([blob], `${props.side}.jpg`, { type: "image/jpeg" })
    shot.value = { file, url: URL.createObjectURL(file) }
    mode.value = "preview"
  }, "image/jpeg", 0.92)
}

function upload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ""
  if (!file) return
  if (!/^image\/(jpeg|png)$/.test(file.type)) {
    error.value = "Chỉ nhận ảnh JPG hoặc PNG."
    return
  }
  shot.value = { file, url: URL.createObjectURL(file) }
  mode.value = "preview"
}

function stop() {
  stream?.getTracks().forEach((t) => t.stop())
  stream = null
  document.body.style.overflow = ""
}
function closeCamera() {
  stop()
  mode.value = "choose"
}
function again() {
  if (shot.value) URL.revokeObjectURL(shot.value.url)
  shot.value = null
  mode.value = "choose"
}
onBeforeUnmount(stop)
const title = computed(() => (props.side === "front" ? "Mặt trước CCCD" : "Mặt sau CCCD"))
</script>
<template>
  <div class="cap">
    <Teleport to="body">
      <div v-if="mode === 'camera'" class="cap-live">
        <video ref="video" autoplay playsinline muted />
        <div class="cap-shade">
          <p class="cap-title">{{ title }}</p>
          <div ref="frame" class="cap-frame"><i /><i /><i /><i /></div>
          <p>Đặt thẻ vừa khung, đủ sáng, không lóa</p>
        </div>
        <div class="cap-bar">
          <button type="button" class="cap-round cap-ghost" aria-label="Đóng camera" @click="closeCamera"><X :size="22" /></button>
          <button type="button" class="cap-shutter" aria-label="Chụp" @click="capture" />
          <span class="cap-round" />
        </div>
      </div>
    </Teleport>
    <div v-if="mode === 'preview' && shot" class="cap-preview">
      <img :src="shot.url" :alt="title" />
      <p>Chữ trên thẻ có đọc rõ không? Ảnh mờ hoặc lóa sẽ đọc sai.</p>
      <div class="cap-actions">
        <button type="button" class="ek-btn ek-btn--ghost" @click="again"><RotateCcw :size="17" /> Chụp lại</button>
        <button type="button" class="ek-btn" @click="emit('done', shot.file)"><Check :size="17" /> Dùng ảnh này</button>
      </div>
    </div>
    <div v-else-if="mode === 'choose'" class="cap-choose">
      <div class="cap-illus" :class="`cap-illus--${side}`"><span /></div>
      <button type="button" class="ek-btn" @click="openCamera"><Camera :size="18" /> Chụp bằng camera</button>
      <label class="ek-btn ek-btn--ghost">
        <ImageUp :size="18" /> Tải ảnh lên
        <input type="file" accept="image/jpeg,image/png" hidden @change="upload" />
      </label>
      <p v-if="error" class="cap-error">{{ error }}</p>
    </div>
  </div>
</template>
<style scoped>
.cap { display: grid; gap: 14px; }
.cap-choose { display: grid; gap: 12px; }
.cap-illus { position: relative; aspect-ratio: 85.6 / 54; border-radius: 16px; border: 2px dashed rgba(255, 255, 255, .35); background: linear-gradient(135deg, rgba(255, 255, 255, .08), rgba(255, 255, 255, .02)); }
.cap-illus span { position: absolute; left: 8%; top: 22%; width: 24%; height: 56%; border-radius: 8px; background: rgba(255, 255, 255, .14); }
.cap-illus--front::after { content: ""; position: absolute; left: 38%; right: 10%; top: 26%; height: 44%; background: repeating-linear-gradient(to bottom, rgba(255, 255, 255, .18) 0 6px, transparent 6px 16px); }
.cap-illus--back span { left: 8%; top: auto; bottom: 12%; width: 84%; height: 22%; border-radius: 4px; background: repeating-linear-gradient(to bottom, rgba(255, 255, 255, .22) 0 4px, transparent 4px 9px); }
.cap-live { position: fixed; inset: 0; z-index: 1000; background: #000; }
.cap-live video { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.cap-shade { position: absolute; inset: 0; display: grid; place-content: center; justify-items: center; gap: 16px; padding: max(24px, env(safe-area-inset-top)) 5vw 130px; pointer-events: none; }
.cap-title { position: relative; z-index: 2; margin: 0; padding: 6px 16px; border-radius: 999px; background: rgba(0, 0, 0, .55); color: #fff; font-size: .95rem; font-weight: 700; }
.cap-frame { position: relative; z-index: 1; width: min(90vw, 560px); aspect-ratio: 85.6 / 54; border-radius: 18px; box-shadow: 0 0 0 200vmax rgba(0, 0, 0, .55); }
.cap-frame i { position: absolute; width: 34px; height: 34px; border: 4px solid #fff; }
.cap-frame i:nth-child(1) { left: -2px; top: -2px; border-right: 0; border-bottom: 0; border-radius: 16px 0 0 0; }
.cap-frame i:nth-child(2) { right: -2px; top: -2px; border-left: 0; border-bottom: 0; border-radius: 0 16px 0 0; }
.cap-frame i:nth-child(3) { left: -2px; bottom: -2px; border-right: 0; border-top: 0; border-radius: 0 0 0 16px; }
.cap-frame i:nth-child(4) { right: -2px; bottom: -2px; border-left: 0; border-top: 0; border-radius: 0 0 16px 0; }
.cap-shade p { position: relative; margin: 0; color: #fff; font-size: .92rem; text-align: center; text-shadow: 0 1px 6px rgba(0, 0, 0, .7); }
.cap-bar { position: absolute; left: 0; right: 0; bottom: max(28px, env(safe-area-inset-bottom)); display: flex; align-items: center; justify-content: space-around; }
.cap-shutter { width: 76px; height: 76px; border-radius: 50%; border: 5px solid rgba(255, 255, 255, .5); background: #fff; background-clip: content-box; padding: 4px; cursor: pointer; }
.cap-shutter:active { transform: scale(.94); }
.cap-round { display: grid; place-items: center; width: 48px; height: 48px; border-radius: 50%; }
.cap-ghost { border: 0; background: rgba(255, 255, 255, .16); color: #fff; cursor: pointer; }
.cap-preview { display: grid; gap: 12px; }
.cap-preview img { width: 100%; border-radius: 16px; }
.cap-preview p { margin: 0; font-size: .88rem; color: rgba(255, 255, 255, .72); }
.cap-actions { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.cap-error { margin: 0; color: #fca5a5; font-size: .88rem; }
</style>
