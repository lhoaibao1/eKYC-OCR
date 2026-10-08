<script setup lang="ts">
// Animated backdrop for the sign-in page: drifting nodes that link up when close (the "3" of the logo is a node
// network), pulled gently toward the cursor. It pauses when the tab is hidden and stays still for reduced motion.
const canvas = ref<HTMLCanvasElement | null>(null)

type Node = { x: number; y: number; vx: number; vy: number; r: number; gold: boolean; phase: number }

let frame = 0
let stop = () => {}

onMounted(() => {
  const el = canvas.value
  const ctx = el?.getContext("2d")
  if (!el || !ctx) return
  const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches
  let w = 0
  let h = 0
  let nodes: Node[] = []
  const mouse = { x: -9999, y: -9999, active: false }
  const link = 150

  function seed() {
    const dpr = Math.min(window.devicePixelRatio || 1, 2)
    w = el!.clientWidth
    h = el!.clientHeight
    el!.width = Math.round(w * dpr)
    el!.height = Math.round(h * dpr)
    ctx!.setTransform(dpr, 0, 0, dpr, 0, 0)
    const count = Math.round(Math.min(140, Math.max(50, (w * h) / 13000)))
    nodes = Array.from({ length: count }, () => ({
      x: Math.random() * w,
      y: Math.random() * h,
      vx: (Math.random() - 0.5) * 0.35,
      vy: (Math.random() - 0.5) * 0.35,
      r: 1.2 + Math.random() * 2.2,
      gold: Math.random() < 0.38,
      phase: Math.random() * Math.PI * 2,
    }))
  }

  function draw(t: number) {
    ctx!.clearRect(0, 0, w, h)
    for (const n of nodes) {
      if (!still) {
        if (mouse.active) {
          const dx = mouse.x - n.x
          const dy = mouse.y - n.y
          const d2 = dx * dx + dy * dy
          if (d2 < 220 * 220 && d2 > 1) {
            const f = 0.012 * (1 - Math.sqrt(d2) / 220)
            n.vx += dx * f * 0.05
            n.vy += dy * f * 0.05
          }
        }
        n.vx *= 0.992
        n.vy *= 0.992
        const speed = Math.hypot(n.vx, n.vy)
        if (speed < 0.08) {
          n.vx += (Math.random() - 0.5) * 0.04
          n.vy += (Math.random() - 0.5) * 0.04
        }
        n.x += n.vx
        n.y += n.vy
        if (n.x < -20) n.x = w + 20
        if (n.x > w + 20) n.x = -20
        if (n.y < -20) n.y = h + 20
        if (n.y > h + 20) n.y = -20
      }
    }
    ctx!.lineWidth = 1
    for (let i = 0; i < nodes.length; i++) {
      const a = nodes[i]!
      for (let j = i + 1; j < nodes.length; j++) {
        const b = nodes[j]!
        const dx = a.x - b.x
        const dy = a.y - b.y
        const d = Math.hypot(dx, dy)
        if (d < link) {
          const alpha = (1 - d / link) * 0.45
          ctx!.strokeStyle = a.gold && b.gold ? `rgba(231,199,124,${alpha})` : `rgba(120,160,255,${alpha * 0.8})`
          ctx!.beginPath()
          ctx!.moveTo(a.x, a.y)
          ctx!.lineTo(b.x, b.y)
          ctx!.stroke()
        }
      }
      if (mouse.active) {
        const d = Math.hypot(a.x - mouse.x, a.y - mouse.y)
        if (d < 180) {
          ctx!.strokeStyle = `rgba(231,199,124,${(1 - d / 180) * 0.5})`
          ctx!.beginPath()
          ctx!.moveTo(a.x, a.y)
          ctx!.lineTo(mouse.x, mouse.y)
          ctx!.stroke()
        }
      }
    }
    for (const n of nodes) {
      const pulse = still ? 1 : 0.75 + 0.25 * Math.sin(t / 900 + n.phase)
      ctx!.beginPath()
      ctx!.arc(n.x, n.y, n.r * pulse + 0.4, 0, Math.PI * 2)
      ctx!.fillStyle = n.gold ? "rgba(231,199,124,.95)" : "rgba(150,185,255,.9)"
      ctx!.shadowColor = n.gold ? "rgba(231,199,124,.8)" : "rgba(120,160,255,.7)"
      ctx!.shadowBlur = 8
      ctx!.fill()
    }
    ctx!.shadowBlur = 0
  }

  function loop(t: number) {
    draw(t)
    frame = requestAnimationFrame(loop)
  }
  function start() {
    cancelAnimationFrame(frame)
    if (still) draw(0)
    else frame = requestAnimationFrame(loop)
  }
  const onMove = (e: PointerEvent) => {
    const rect = el.getBoundingClientRect()
    mouse.x = e.clientX - rect.left
    mouse.y = e.clientY - rect.top
    mouse.active = true
  }
  const onLeave = () => {
    mouse.active = false
  }
  const onVisible = () => (document.hidden ? cancelAnimationFrame(frame) : start())
  const resize = new ResizeObserver(() => {
    seed()
    if (still) draw(0)
  })
  resize.observe(el)
  window.addEventListener("pointermove", onMove, { passive: true })
  document.addEventListener("pointerleave", onLeave)
  document.addEventListener("visibilitychange", onVisible)
  seed()
  start()
  stop = () => {
    cancelAnimationFrame(frame)
    resize.disconnect()
    window.removeEventListener("pointermove", onMove)
    document.removeEventListener("pointerleave", onLeave)
    document.removeEventListener("visibilitychange", onVisible)
  }
})
onBeforeUnmount(() => stop())
</script>
<template>
  <div class="backdrop" aria-hidden="true">
    <div class="backdrop__aurora backdrop__aurora--a" />
    <div class="backdrop__aurora backdrop__aurora--b" />
    <div class="backdrop__aurora backdrop__aurora--c" />
    <div class="backdrop__grid" />
    <canvas ref="canvas" class="backdrop__canvas" />
    <div class="backdrop__vignette" />
  </div>
</template>
<style scoped>
.backdrop {
  position: fixed;
  inset: 0;
  overflow: hidden;
  background: radial-gradient(120% 90% at 20% 10%, #102a6b 0%, #071338 45%, #030a22 100%);
  z-index: 0;
}
.backdrop__canvas { position: absolute; inset: 0; width: 100%; height: 100%; }
.backdrop__aurora {
  position: absolute;
  border-radius: 50%;
  filter: blur(90px);
  opacity: .55;
  will-change: transform;
}
.backdrop__aurora--a {
  width: 46vw; height: 46vw; left: -10vw; top: -14vw;
  background: radial-gradient(circle, #2d5bd6 0%, transparent 70%);
  animation: aurora-a 22s ease-in-out infinite alternate;
}
.backdrop__aurora--b {
  width: 40vw; height: 40vw; right: -8vw; bottom: -16vw;
  background: radial-gradient(circle, #c4952f 0%, transparent 70%);
  opacity: .42;
  animation: aurora-b 26s ease-in-out infinite alternate;
}
.backdrop__aurora--c {
  width: 30vw; height: 30vw; left: 38vw; top: 30vh;
  background: radial-gradient(circle, #6a3fd0 0%, transparent 70%);
  opacity: .28;
  animation: aurora-c 30s ease-in-out infinite alternate;
}
.backdrop__grid {
  position: absolute;
  inset: 0;
  background-image:
    linear-gradient(rgba(255, 255, 255, .035) 1px, transparent 1px),
    linear-gradient(90deg, rgba(255, 255, 255, .035) 1px, transparent 1px);
  background-size: 56px 56px;
  mask-image: radial-gradient(ellipse at center, #000 30%, transparent 75%);
}
.backdrop__vignette {
  position: absolute;
  inset: 0;
  background: radial-gradient(ellipse at center, transparent 55%, rgba(2, 6, 20, .55) 100%);
  pointer-events: none;
}
@keyframes aurora-a { to { transform: translate(14vw, 10vh) scale(1.15); } }
@keyframes aurora-b { to { transform: translate(-16vw, -12vh) scale(1.2); } }
@keyframes aurora-c { to { transform: translate(-12vw, 14vh) scale(.85); } }
@media (prefers-reduced-motion: reduce) {
  .backdrop__aurora { animation: none; }
}
</style>
