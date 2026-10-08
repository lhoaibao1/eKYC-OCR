<script setup lang="ts">
// A QR code with the brand mark in the middle. It uses the highest error correction (H, ~30% of the code can be
// covered), keeps the mark under a quarter of the width, and a wide white quiet zone, so phone cameras read it.
// Drawn at 3× on a canvas and shown as an image (sharp, and it can be long-pressed to save).
import QRCode from "qrcode"

const props = withDefaults(defineProps<{ text: string; size?: number }>(), { size: 220 })
const look = useAppearance()
const src = ref("")

function loadImage(url: string) {
  return new Promise<HTMLImageElement | null>((resolve) => {
    const img = new Image()
    img.onload = () => resolve(img)
    img.onerror = () => resolve(null)
    img.src = url
  })
}

async function draw() {
  if (!props.text) return (src.value = "")
  const px = props.size * 3
  const canvas = document.createElement("canvas")
  await QRCode.toCanvas(canvas, props.text, { errorCorrectionLevel: "H", margin: 3, width: px, color: { dark: "#0b1a4aff", light: "#ffffffff" } })
  const ctx = canvas.getContext("2d")!
  const mark = look.data.value?.data.sidebar_mark_url || look.data.value?.data.favicon_url || ""
  const logo = mark ? await loadImage(mark) : null
  if (logo) {
    const box = Math.round(px * 0.24)
    const x = (px - box) / 2
    ctx.fillStyle = "#ffffff"
    ctx.beginPath()
    ctx.roundRect(x, x, box, box, box * 0.2)
    ctx.fill()
    const pad = box * 0.08
    ctx.drawImage(logo, x + pad, x + pad, box - pad * 2, box - pad * 2)
  }
  src.value = canvas.toDataURL("image/png")
}
watch(() => [props.text, look.data.value?.data.sidebar_mark_url], draw, { immediate: true })
</script>
<template>
  <img v-if="src" :src="src" :width="size" :height="size" alt="Mã QR" class="bqr" />
</template>
<style scoped>
.bqr { display: block; border-radius: 16px; background: #fff; image-rendering: auto; }
</style>
