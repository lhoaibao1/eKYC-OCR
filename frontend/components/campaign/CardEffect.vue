<script setup lang="ts">
// The effect inside one campaign card (owner, 2026-10-10: "hiệu ứng là nó nằm từng offer chiến dịch"): fireworks
// bursting now and then, or paper confetti drifting down, drawn on a canvas over the card's picture and clipped to
// it — never over the page. It runs only while the card is on screen and the tab is visible, takes no clicks, and
// is off for people whose phone asks for less motion.
const props = defineProps<{ kind: string }>()
const box = ref<HTMLElement>()
const canvas = ref<HTMLCanvasElement>()
type P = { x: number; y: number; vx: number; vy: number; life: number; max: number; c: string; s: number; r: number; vr: number }
const COLORS = ["#6A4BFF", "#A24BFF", "#FF6FA8", "#FFC93C", "#00A870", "#2F7BFF", "#FF3D57", "#FF8A00", "#FFFFFF"]
const pick = <T,>(l: T[]) => l[Math.floor(Math.random() * l.length)]!
let parts: P[] = []
let raf = 0
let visible = false
let w = 0
let h = 0
let nextBurst = 0
let io: IntersectionObserver | null = null
let ro: ResizeObserver | null = null

function size() {
  const el = canvas.value
  const b = box.value
  if (!el || !b) return
  const dpr = Math.min(window.devicePixelRatio || 1, 2)
  w = b.clientWidth
  h = b.clientHeight
  el.width = w * dpr
  el.height = h * dpr
  el.getContext("2d")?.setTransform(dpr, 0, 0, dpr, 0, 0)
}
function burst() {
  const x = w * (0.2 + Math.random() * 0.6)
  const y = h * (0.15 + Math.random() * 0.4)
  const cs = [pick(COLORS), pick(COLORS), "#FFFFFF"]
  const n = 34
  for (let i = 0; i < n; i++) {
    const a = (i / n) * Math.PI * 2 + Math.random() * 0.2
    const sp = 1.2 + Math.random() * 2
    const max = 45 + Math.random() * 25
    parts.push({ x, y, vx: Math.cos(a) * sp, vy: Math.sin(a) * sp, life: max, max, c: pick(cs), s: 1.3 + Math.random() * 1.2, r: 0, vr: 0 })
  }
}
function paper(n: number) {
  for (let i = 0; i < n; i++) {
    const max = 160 + Math.random() * 80
    parts.push({ x: Math.random() * w, y: -10 - Math.random() * 30, vx: (Math.random() - 0.5) * 0.8, vy: 0.6 + Math.random() * 0.9, life: max, max, c: pick(COLORS.slice(0, 8)), s: 4 + Math.random() * 4, r: Math.random() * Math.PI, vr: (Math.random() - 0.5) * 0.2 })
  }
}
function tick(t: number) {
  raf = 0
  const ctx = canvas.value?.getContext("2d")
  if (!ctx || !visible || document.hidden) return
  if (props.kind === "fireworks" && t > nextBurst) {
    burst()
    nextBurst = t + 1400 + Math.random() * 900
  }
  if (props.kind === "confetti" && parts.length < 36 && Math.random() < 0.35) paper(1)
  ctx.clearRect(0, 0, w, h)
  parts = parts.filter((p) => p.life > 0 && p.y < h + 12)
  for (const p of parts) {
    p.life--
    if (props.kind === "fireworks") {
      p.vy += 0.03
      p.vx *= 0.97
      p.vy *= 0.97
    } else {
      p.vx += Math.sin((p.max - p.life) / 14) * 0.03
      p.r += p.vr
    }
    p.x += p.vx
    p.y += p.vy
    ctx.globalAlpha = props.kind === "fireworks" ? Math.max(0, p.life / p.max) : Math.min(1, p.life / 30)
    ctx.fillStyle = p.c
    if (props.kind === "fireworks") {
      ctx.beginPath()
      ctx.arc(p.x, p.y, p.s, 0, Math.PI * 2)
      ctx.fill()
    } else {
      ctx.save()
      ctx.translate(p.x, p.y)
      ctx.rotate(p.r)
      ctx.fillRect(-p.s / 2, -p.s / 4, p.s, p.s / 2 + Math.abs(Math.sin(p.r)) * p.s / 2)
      ctx.restore()
    }
  }
  ctx.globalAlpha = 1
  raf = requestAnimationFrame(tick)
}
function run() {
  if (!raf && visible && !document.hidden) raf = requestAnimationFrame(tick)
}
const onVisibility = () => run()
onMounted(() => {
  if (window.matchMedia("(prefers-reduced-motion: reduce)").matches || !box.value) return
  size()
  ro = new ResizeObserver(size)
  ro.observe(box.value)
  io = new IntersectionObserver(([e]) => {
    visible = Boolean(e?.isIntersecting)
    run()
  })
  io.observe(box.value)
  document.addEventListener("visibilitychange", onVisibility)
})
onBeforeUnmount(() => {
  if (raf) cancelAnimationFrame(raf)
  io?.disconnect()
  ro?.disconnect()
  document.removeEventListener("visibilitychange", onVisibility)
})
</script>
<template>
  <span ref="box" class="card-fx" aria-hidden="true"><canvas ref="canvas" /></span>
</template>
<style scoped>
.card-fx { position: absolute; inset: 0; z-index: 1; pointer-events: none; overflow: hidden; border-radius: inherit; }
.card-fx canvas { width: 100%; height: 100%; display: block; }
</style>
