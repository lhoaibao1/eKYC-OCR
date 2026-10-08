<script setup lang="ts">
import { Check, LoaderCircle, RefreshCw, Smartphone, SmartphoneNfc, WifiOff } from "lucide-vue-next"

// "Continue on your phone": the QR code while nobody has scanned it; once a phone has opened the link the code
// goes away (it can only be used once) and this shows that the phone is connected and which step it is on,
// live. If the phone drops off again, it offers a fresh code. Used on the eKYC site and in the app.
const props = defineProps<{ url: string; active: boolean; step: string; busy?: boolean }>()
const emit = defineEmits<{ cancel: []; retry: [] }>()

const stages = [
  { key: "front", label: "Chụp mặt trước CCCD" },
  { key: "back", label: "Chụp mặt sau CCCD" },
  { key: "info", label: "Kiểm tra thông tin trên thẻ" },
  { key: "face", label: "Xác thực khuôn mặt" },
  { key: "sending", label: "Gửi hồ sơ" },
]
const current = computed(() => stages.findIndex((s) => s.key === props.step)) // -1: still on the first screen

// Once a phone has connected the code stays gone; if the phone then goes quiet, offer a new one.
const seen = ref(false)
watch(() => props.active, (on) => on && (seen.value = true), { immediate: true })
watch(() => props.url, () => (seen.value = false))
const state = computed<"scan" | "live" | "lost">(() => (props.active ? "live" : seen.value ? "lost" : "scan"))
</script>
<template>
  <section class="pl" :data-state="state">
    <div class="pl-badge" :class="{ 'pl-badge--live': state === 'live', 'pl-badge--lost': state === 'lost' }">
      <span class="pl-ring" /><span class="pl-ring pl-ring--2" />
      <component :is="state === 'lost' ? WifiOff : state === 'live' ? SmartphoneNfc : Smartphone" :size="30" />
    </div>

    <Transition name="pl-swap" mode="out-in">
      <div v-if="state === 'scan'" key="scan" class="pl-body">
        <div class="pl-title" role="heading" aria-level="2">Vui lòng tiếp tục trên điện thoại</div>
        <p class="pl-sub">Mở camera điện thoại và quét mã bên dưới.</p>
        <div class="pl-qr"><BrandQR :text="url" :size="220" /></div>
        <p class="pl-hint"><LoaderCircle :size="15" class="pl-spin" /> Đang chờ quét mã…</p>
        <p class="pl-note">Mã chỉ dùng được một lần, trong 30 phút.</p>
      </div>

      <div v-else-if="state === 'live'" key="live" class="pl-body">
        <div class="pl-title" role="heading" aria-level="2">Đã kết nối với điện thoại</div>
        <p class="pl-sub">Vui lòng tiếp tục trên điện thoại. Trang này tạm dừng và tự cập nhật.</p>
        <ol class="pl-steps">
          <li v-for="(st, i) in stages" :key="st.key" :class="{ 'pl-done': i < current, 'pl-now': i === current || (current < 0 && i === 0) }">
            <span class="pl-dot">
              <Check v-if="i < current" :size="14" />
              <LoaderCircle v-else-if="i === current || (current < 0 && i === 0)" :size="14" class="pl-spin" />
            </span>
            <span>{{ st.label }}</span>
          </li>
        </ol>
        <p class="pl-note">Đừng đóng trang này cho đến khi điện thoại gửi xong.</p>
      </div>

      <div v-else key="lost" class="pl-body">
        <div class="pl-title" role="heading" aria-level="2">Điện thoại đã ngắt kết nối</div>
        <p class="pl-sub">Phiên trên điện thoại đã kết thúc hoặc hết hạn. Lấy mã mới để làm tiếp trên điện thoại, hoặc làm ngay trên máy tính.</p>
        <button type="button" class="pl-btn" :disabled="busy" @click="emit('retry')"><RefreshCw :size="17" /> Lấy mã QR mới</button>
      </div>
    </Transition>

    <button type="button" class="pl-btn pl-btn--ghost" :disabled="busy" @click="emit('cancel')">Hủy, tiếp tục trên máy tính</button>
  </section>
</template>
<style scoped>
.pl { display: grid; justify-items: center; gap: 18px; width: 100%; max-width: 420px; margin: 0 auto; padding: 26px 22px 22px; border-radius: 24px; color: #fff; text-align: center; background: linear-gradient(160deg, #16295c, #0b1330 70%); border: 1px solid rgba(255, 255, 255, .12); box-shadow: 0 24px 60px -30px rgba(2, 8, 30, .8); }
.pl-badge { position: relative; display: grid; place-items: center; width: 64px; height: 64px; border-radius: 20px; background: rgba(96, 165, 250, .16); color: #93c5fd; transition: background .4s ease, color .4s ease; }
.pl-badge--live { background: rgba(34, 197, 94, .18); color: #4ade80; }
.pl-badge--lost { background: rgba(251, 191, 36, .16); color: #fbbf24; }
.pl-ring { position: absolute; inset: 0; border-radius: 20px; border: 2px solid currentColor; opacity: 0; }
.pl-badge--live .pl-ring { animation: pl-pulse 2.2s ease-out infinite; }
.pl-badge--live .pl-ring--2 { animation-delay: 1.1s; }
.pl-body { display: grid; justify-items: center; gap: 12px; width: 100%; }
/* not an <h2>: the app theme forces its own colour on headings, which made this title dark-on-dark */
.pl-title { margin: 0; font-size: 1.3rem; font-weight: 800; line-height: 1.25; color: #fff; letter-spacing: -.01em; }
.pl-sub { margin: 0; font-size: .92rem; line-height: 1.5; color: rgba(255, 255, 255, .72); }
.pl-qr { padding: 6px; border-radius: 18px; background: #fff; box-shadow: 0 16px 40px -20px rgba(0, 0, 0, .8); }
.pl-hint { display: flex; align-items: center; gap: 8px; margin: 0; font-size: .92rem; font-weight: 600; color: #fde68a; }
.pl-note { margin: 0; font-size: .8rem; color: rgba(255, 255, 255, .5); }
.pl-steps { display: grid; gap: 4px; width: 100%; margin: 4px 0 0; padding: 0; list-style: none; text-align: left; }
.pl-steps li { display: flex; align-items: center; gap: 12px; padding: 9px 12px; border-radius: 12px; font-size: .94rem; color: rgba(255, 255, 255, .45); transition: background .3s ease, color .3s ease; }
.pl-dot { flex: none; display: grid; place-items: center; width: 24px; height: 24px; border-radius: 50%; border: 2px solid rgba(255, 255, 255, .22); }
.pl-steps .pl-done { color: rgba(255, 255, 255, .85); }
.pl-steps .pl-done .pl-dot { border-color: #22c55e; background: #22c55e; color: #052e16; }
.pl-steps .pl-now { color: #fff; font-weight: 700; background: rgba(255, 255, 255, .08); }
.pl-steps .pl-now .pl-dot { border-color: #fbbf24; color: #fbbf24; }
.pl-btn { display: inline-flex; align-items: center; justify-content: center; gap: 8px; width: 100%; min-height: 50px; padding: 0 18px; border: 0; border-radius: 14px; background: linear-gradient(135deg, #3b82f6, #2563eb); color: #fff; font: inherit; font-weight: 700; font-size: .98rem; cursor: pointer; touch-action: manipulation; }
.pl-btn--ghost { background: rgba(255, 255, 255, .1); }
.pl-btn:disabled { opacity: .5; cursor: default; }
.pl-spin { animation: pl-rot 1s linear infinite; }
.pl-swap-enter-active, .pl-swap-leave-active { transition: opacity .28s ease, transform .28s ease; }
.pl-swap-enter-from { opacity: 0; transform: translateY(10px) scale(.98); }
.pl-swap-leave-to { opacity: 0; transform: translateY(-6px) scale(.98); }
@keyframes pl-pulse { from { transform: scale(1); opacity: .6; } to { transform: scale(1.7); opacity: 0; } }
@keyframes pl-rot { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { .pl-badge--live .pl-ring, .pl-spin { animation: none; } .pl-swap-enter-active, .pl-swap-leave-active { transition: none; } }
</style>
