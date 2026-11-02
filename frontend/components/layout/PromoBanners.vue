<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { ChevronLeft, ChevronRight, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"

// Banner thông báo (owner, 2026-10-26: "giới thiệu camp hot … k phải reload là nó xuất hiện mà khi người dùng lâu k
// truy cập sẽ hiện ra, banner bấm vào sẽ qua link … kiểu slider"). On opening the app, if this device has not used
// it for longer than the owner's setting (default a day), the live banners slide by; a tap opens the banner's link.
// A reload or moving between pages never brings it back. Backend: promo_banners.go; set up in Cài đặt → Banner thông
// báo (which can also preview it: the "hub-promo-preview" event).
type Banner = { id: string; image_url: string; title: string; link: string }
const SEEN = "hub_active_at"
const q = useQuery({ queryKey: ["/api/v1/tenant/promo-banners"], queryFn: () => api<{ data: { every_hours: number; items: Banner[] } }>("/api/v1/tenant/promo-banners"), staleTime: 300_000 })
const shown = ref<Banner[]>([])
const at = ref(0)
// The card takes the picture's shape (owner, 2026-11-02, a landscape GIF shrunk to 460px on a computer: "wtf men?"):
// as wide as the screen allows, up to 1000px, but never taller than 80% of the screen; phones stay full width.
const ratio = ref(0)
const cardStyle = computed(() => (ratio.value ? { width: `min(1000px, 100%, calc(80vh * ${ratio.value.toFixed(4)}))` } : {}))
let away = 0 // ms since this device was last active, read once when the app opens

function stamp() {
  try { localStorage.setItem(SEEN, String(Date.now())) } catch {}
}
function onVisible() {
  if (document.visibilityState === "hidden") stamp()
}
let timer = 0
onMounted(() => {
  let last = 0
  try { last = Number(localStorage.getItem(SEEN) || 0) } catch {}
  away = last ? Date.now() - last : Number.POSITIVE_INFINITY
  stamp()
  timer = window.setInterval(() => { if (document.visibilityState === "visible") stamp() }, 5 * 60_000)
  document.addEventListener("visibilitychange", onVisible)
  window.addEventListener("hub-promo-preview", preview as EventListener)
})
onBeforeUnmount(() => {
  window.clearInterval(timer)
  document.removeEventListener("visibilitychange", onVisible)
  window.removeEventListener("hub-promo-preview", preview as EventListener)
  stopAuto()
})
const decided = ref(false)
watch(() => q.data.value?.data, (d) => {
  if (!d || decided.value) return
  decided.value = true
  if (d.items.length && away > d.every_hours * 3_600_000) open(d.items)
}, { immediate: true })
function preview(e: CustomEvent<Banner[]>) {
  if (e.detail?.length) open(e.detail)
}
function open(items: Banner[]) {
  // The first picture is loaded before the card shows, so it opens at its final size.
  const img = new Image()
  const show = () => {
    ratio.value = img.naturalHeight ? img.naturalWidth / img.naturalHeight : 0
    shown.value = items
    at.value = 0
    startAuto()
  }
  img.onload = show
  img.onerror = show
  img.src = items[0]!.image_url
}
function close() {
  shown.value = []
  stopAuto()
}
let auto = 0
function startAuto() {
  stopAuto()
  if (shown.value.length > 1) auto = window.setInterval(() => go(1), 5000)
}
function stopAuto() {
  window.clearInterval(auto)
}
function go(step: number) {
  const n = shown.value.length
  if (n) at.value = (at.value + step + n) % n
}
function pick(i: number) {
  at.value = i
  startAuto()
}
function follow(b: Banner) {
  if (!b.link) return
  close()
  if (b.link.startsWith("/")) navigateTo(b.link)
  else window.open(b.link, "_blank", "noopener")
}
let x0 = 0
const touchStart = (e: TouchEvent) => { x0 = e.touches[0]?.clientX ?? 0 }
const touchEnd = (e: TouchEvent) => {
  const dx = (e.changedTouches[0]?.clientX ?? 0) - x0
  if (Math.abs(dx) > 40) { go(dx < 0 ? 1 : -1); startAuto() }
}
</script>

<template>
  <Teleport to="body">
    <Transition name="promo">
      <div v-if="shown.length" class="promo" role="dialog" aria-modal="true" aria-label="Thông báo" @click.self="close">
        <section class="promo__card" :style="cardStyle">
          <button type="button" class="promo__x" aria-label="Đóng" @click="close"><X :size="18" /></button>
          <div class="promo__view" @touchstart.passive="touchStart" @touchend="touchEnd">
            <div class="promo__track" :style="{ transform: `translateX(-${at * 100}%)` }">
              <button v-for="b in shown" :key="b.id" type="button" class="promo__slide" :class="{ 'promo__slide--link': b.link }" :aria-label="b.title || 'Banner'" @click="follow(b)">
                <img :src="b.image_url" :alt="b.title" draggable="false" />
                <span v-if="b.title" class="promo__title">{{ b.title }}</span>
              </button>
            </div>
            <template v-if="shown.length > 1">
              <button type="button" class="promo__nav promo__nav--l" aria-label="Banner trước" @click="go(-1); startAuto()"><ChevronLeft :size="20" /></button>
              <button type="button" class="promo__nav promo__nav--r" aria-label="Banner sau" @click="go(1); startAuto()"><ChevronRight :size="20" /></button>
            </template>
          </div>
          <div v-if="shown.length > 1" class="promo__dots">
            <button v-for="(b, i) in shown" :key="b.id" type="button" :aria-label="`Banner ${i + 1}`" :aria-current="i === at" @click="pick(i)" />
          </div>
        </section>
      </div>
    </Transition>
  </Teleport>
</template>

<style>
.promo { position: fixed; inset: 0; z-index: 950; display: grid; place-items: center; padding: 20px; background: rgba(5, 4, 15, .62); -webkit-backdrop-filter: blur(6px); backdrop-filter: blur(6px); }
.promo__card { position: relative; width: min(460px, 100%); display: grid; gap: 12px; }
.promo__x { position: absolute; top: -14px; right: -10px; z-index: 3; display: grid; place-items: center; width: 36px; height: 36px; border: 0; border-radius: 50%; background: #fff; color: #111; box-shadow: 0 4px 14px rgba(0, 0, 0, .3); cursor: pointer; }
.promo__view { position: relative; overflow: hidden; border-radius: 22px; box-shadow: 0 24px 60px rgba(0, 0, 0, .45); background: #14122b; }
.promo__track { display: flex; transition: transform .45s cubic-bezier(.2, .8, .2, 1); }
.promo__slide { position: relative; flex: 0 0 100%; padding: 0; border: 0; background: transparent; cursor: default; display: block; -webkit-touch-callout: none; }
.promo__slide--link { cursor: pointer; }
.promo__slide img { display: block; width: 100%; max-height: 80vh; object-fit: contain; user-select: none; }
.promo__title { position: absolute; left: 0; right: 0; bottom: 0; padding: 28px 16px 14px; background: linear-gradient(180deg, transparent, rgba(5, 4, 15, .78)); color: #fff; font-size: 15px; font-weight: 700; text-align: left; }
.promo__nav { position: absolute; top: 50%; z-index: 2; display: grid; place-items: center; width: 34px; height: 34px; margin-top: -17px; border: 0; border-radius: 50%; background: rgba(255, 255, 255, .85); color: #111; cursor: pointer; }
.promo__nav--l { left: 10px; }
.promo__nav--r { right: 10px; }
.promo__dots { display: flex; justify-content: center; gap: 6px; }
.promo__dots button { width: 8px; height: 8px; padding: 0; border: 0; border-radius: 99px; background: rgba(255, 255, 255, .45); cursor: pointer; transition: width .25s ease, background .25s ease; }
.promo__dots button[aria-current="true"] { width: 22px; background: #fff; }
.promo-enter-active, .promo-leave-active { transition: opacity .25s ease; }
.promo-enter-active .promo__card, .promo-leave-active .promo__card { transition: transform .3s cubic-bezier(.2, .8, .2, 1); }
.promo-enter-from, .promo-leave-to { opacity: 0; }
.promo-enter-from .promo__card, .promo-leave-to .promo__card { transform: translateY(16px) scale(.97); }
@media (hover: none) { .promo__nav { display: none; } }
</style>
