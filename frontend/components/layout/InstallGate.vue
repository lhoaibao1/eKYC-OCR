<script setup lang="ts">
import { Check, Copy, EllipsisVertical, Ellipsis, Share, SquarePlus } from "lucide-vue-next"
import { usePwa } from "~/composables/usePwa"

// Phones must use the installed app (owner, 2026-10-08). Shown over every page on a phone browser that is not the
// installed app, except links that must open where they land (email confirm / password reset, eKYC, legal pages).
const route = useRoute()
const pwa = usePwa()
const ready = ref(false)
const inside = ref(false)
const manual = ref(false)
const copied = ref(false)
onMounted(() => {
  inside.value = pwa.standalone()
  ready.value = true
})
const exempt = ["/confirm-email", "/verify-email", "/reset-password", "/privacy", "/terms", "/ekyc", "/econtract", "/dk/", "/xac-thuc"]
const show = computed(() =>
  ready.value && pwa.phone && !inside.value && !location.host.startsWith("ekyc.") && !location.host.startsWith("doisoat.") && !location.host.startsWith("uat-") && !exempt.some((p) => route.path.startsWith(p)))

const mode = computed(() => {
  if (pwa.state.installed) return "done"
  if (pwa.android && pwa.inApp) return "android-inapp"
  if (pwa.android) return "android"
  if (pwa.inApp) return "ios-inapp"
  if (pwa.iosSafari) return "ios-safari"
  return "ios-other"
})

async function install() {
  const res = await pwa.install()
  if (res === "unavailable") manual.value = true
}
async function copyLink() {
  try {
    await navigator.clipboard.writeText(location.href)
    copied.value = true
  } catch {}
}
watch(show, (on) => {
  if (import.meta.client) document.documentElement.style.overflow = on ? "hidden" : ""
})
</script>

<template>
  <div v-if="show" class="ig" role="dialog" aria-modal="true" aria-labelledby="ig-title">
    <div class="ig__card">
      <img :src="'/api/v1/pwa/icon-192.png'" alt="" class="ig__icon" width="88" height="88" />
      <h1 id="ig-title">Cài ứng dụng 3RDVN</h1>
      <p class="ig__sub">Trên điện thoại, 3RDHub Vietnam dùng qua ứng dụng. Cài một lần, sau đó mở từ màn hình chính.</p>

      <template v-if="mode === 'done'">
        <p class="ig__ok"><Check :size="20" /> Đã cài xong</p>
        <p class="ig__sub">Mở biểu tượng <b>3RDVN</b> trên màn hình chính để tiếp tục.</p>
      </template>

      <template v-else-if="mode === 'android'">
        <button type="button" class="ig__btn" @click="install">Cài đặt</button>
        <ol v-if="manual" class="ig__steps">
          <li><span>1</span>Bấm <EllipsisVertical :size="18" class="ig__glyph" /> ở góc trên bên phải trình duyệt</li>
          <li><span>2</span>Chọn <b>Cài đặt ứng dụng</b> hoặc <b>Thêm vào màn hình chính</b></li>
          <li><span>3</span>Bấm <b>Cài đặt</b></li>
        </ol>
        <p class="ig__hint">Đã cài rồi? Mở biểu tượng <b>3RDVN</b> trên màn hình chính.</p>
      </template>

      <template v-else-if="mode === 'android-inapp'">
        <a :href="pwa.chromeIntent()" class="ig__btn">Mở bằng Chrome để cài</a>
        <p class="ig__hint">Zalo / Facebook không cài được ứng dụng. Bấm nút trên, trang sẽ mở trong Chrome, rồi bấm <b>Cài đặt</b>.</p>
      </template>

      <template v-else-if="mode === 'ios-inapp'">
        <ol class="ig__steps">
          <li><span>1</span>Bấm <Ellipsis :size="18" class="ig__glyph" /> ở góc trên bên phải</li>
          <li><span>2</span>Chọn <b>Mở bằng trình duyệt</b> (Safari)</li>
          <li><span>3</span>Trong Safari làm theo hướng dẫn để cài</li>
        </ol>
        <button type="button" class="ig__btn ig__btn--ghost" @click="copyLink"><Copy :size="18" /> {{ copied ? "Đã sao chép link" : "Sao chép link để dán vào Safari" }}</button>
      </template>

      <template v-else>
        <ol class="ig__steps">
          <li v-if="mode === 'ios-safari'"><span>1</span>Bấm nút Chia sẻ <Share :size="18" class="ig__glyph" /> ở thanh dưới cùng</li>
          <li v-else><span>1</span>Bấm nút Chia sẻ <Share :size="18" class="ig__glyph" /> cạnh thanh địa chỉ</li>
          <li><span>2</span>Kéo xuống, chọn <b>Thêm vào MH chính</b> <SquarePlus :size="18" class="ig__glyph" /></li>
          <li><span>3</span>Bấm <b>Thêm</b> ở góc trên bên phải</li>
        </ol>
        <p class="ig__hint">iPhone không cho trang web tự cài, chỉ cài được qua nút Chia sẻ của trình duyệt.</p>
      </template>
    </div>
    <div v-if="mode === 'ios-safari'" class="ig__arrow" aria-hidden="true">↓</div>
  </div>
</template>

<style scoped>
.ig {
  position: fixed; inset: 0; z-index: 2147483000; display: flex; flex-direction: column; align-items: center; justify-content: center;
  padding: calc(24px + env(safe-area-inset-top)) 16px calc(24px + env(safe-area-inset-bottom));
  background: linear-gradient(170deg, #0b2a6f, #011e6c 55%, #061238); overflow-y: auto;
}
.ig__card {
  width: 100%; max-width: 400px; display: grid; justify-items: center; gap: 12px; padding: 28px 20px 24px;
  border-radius: 24px; background: #fff; color: #0f1733; text-align: center; box-shadow: 0 30px 60px -20px rgba(0, 0, 0, .5);
}
.ig__icon { width: 88px; height: 88px; border-radius: 22px; box-shadow: 0 6px 18px rgba(1, 30, 108, .2); }
.ig h1 { margin: 4px 0 0; font-size: 1.35rem; font-weight: 750; color: #0f1733 !important; }
.ig__sub { margin: 0; font-size: .95rem; line-height: 1.5; color: #5d6685; }
.ig__btn {
  display: inline-flex; align-items: center; justify-content: center; gap: 8px; width: 100%; min-height: 52px; margin-top: 6px;
  border: 0; border-radius: 14px; background: #011e6c; color: #fff !important; font: inherit; font-size: 1.05rem; font-weight: 700;
  text-decoration: none; cursor: pointer;
}
.ig__btn--ghost { background: #eef1f8; color: #011e6c !important; font-size: .95rem; min-height: 46px; }
.ig__steps { width: 100%; margin: 6px 0 0; padding: 0; list-style: none; display: grid; gap: 10px; text-align: left; }
.ig__steps li { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; padding: 12px 14px; border-radius: 14px; background: #f4f6fb; font-size: .95rem; line-height: 1.4; }
.ig__steps li > span { flex: none; width: 24px; height: 24px; border-radius: 50%; display: grid; place-items: center; background: #011e6c; color: #fff; font-size: .8rem; font-weight: 700; margin-right: 4px; }
.ig__glyph { color: #1557d4; vertical-align: -3px; }
.ig__hint { margin: 2px 0 0; font-size: .85rem; line-height: 1.45; color: #5d6685; }
.ig__ok { display: inline-flex; align-items: center; gap: 6px; margin: 6px 0 0; font-weight: 700; color: #1f8a4c; }
.ig__arrow { margin-top: 18px; font-size: 40px; line-height: 1; color: #fff; }
</style>
