<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { saveAppearance, useAppearance } from "~/composables/useAppearance"
import { normalizeImage } from "~/lib/image/normalize"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Cài đặt → Thương hiệu → Ứng dụng điện thoại (owner, 2026-10-09: "icon app với ảnh mở màn k cho thay đổi là
// sao"): the home-screen icon, the launch screen (image + size) and the name under the icon. The launch screen is
// always on the app's dark ground (owner, 2026-10-30: no green screen before the app), so there is no colour to pick.
// The server draws every size from these (backend/server/pwa.go). Phones take them when the app is added.
const { can } = useAccess()
const manage = computed(() => can("settings.manage"))
const look = useAppearance()
const client = useQueryClient()
const app = computed(() => look.data.value?.data.app)
const productName = computed(() => look.data.value?.data.product_name || "3RDHub Vietnam")
const form = reactive({ splash_bg: "#011e6c", splash_size: 60, short_name: "" })
watch(app, (v) => {
  if (!v) return
  form.splash_bg = v.splash_bg || "#011e6c"
  form.splash_size = v.splash_size || 60
  form.short_name = v.short_name || ""
}, { immediate: true })
const busy = ref(false)
const stamp = ref(Date.now()) // new preview after each change
const iconPreview = computed(() => `/api/v1/pwa/icon-192.png?t=${stamp.value}`)
const splashImage = computed(() => app.value?.splash_url || app.value?.icon_url || "")
const ground = "#07060f"
const nameUnderIcon = computed(() => form.short_name || productName.value.slice(0, 12))

async function upload(kind: "icon" | "splash", event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  busy.value = true
  try {
    const body = new FormData()
    body.set("kind", kind)
    body.set("file", await normalizeImage(file))
    const res = await fetch(`/api/v1/tenant/appearance/app-asset?kind=${kind}`, { method: "POST", credentials: "include", body })
    const payload = await res.json()
    if (!res.ok) throw new Error(payload?.error?.message || "Không tải được ảnh")
    client.setQueryData(["appearance"], payload)
    stamp.value = Date.now()
    toast({ tone: "success", title: kind === "icon" ? "Đã đổi icon app" : "Đã đổi ảnh mở màn" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tải được ảnh") })
  } finally {
    busy.value = false
    input.value = ""
  }
}
async function remove(kind: "icon" | "splash") {
  busy.value = true
  try {
    const res = await fetch(`/api/v1/tenant/appearance/app-asset?kind=${kind}`, { method: "DELETE", credentials: "include" })
    const payload = await res.json()
    if (!res.ok) throw new Error(payload?.error?.message || "Không gỡ được ảnh")
    client.setQueryData(["appearance"], payload)
    stamp.value = Date.now()
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gỡ được ảnh") })
  } finally {
    busy.value = false
  }
}
async function save() {
  busy.value = true
  try {
    await saveAppearance({ app: { ...(app.value ?? { icon_url: "", splash_url: "" }), splash_bg: form.splash_bg, splash_size: Number(form.splash_size), short_name: form.short_name.trim() } })
    stamp.value = Date.now()
    toast({ tone: "success", title: "Đã lưu" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="nova-card st-card pwa">
    <header class="st-card__head"><h2>Ứng dụng điện thoại</h2></header>
    <p class="pwa__note">Icon trên màn hình chính, màn hình mở app và tên dưới icon của app cài trên điện thoại. Đổi xong, ai đã cài app cần <b>xóa app khỏi màn hình chính rồi cài lại</b> thì máy mới lấy icon và màn hình mở app mới.</p>

    <div class="pwa__grid">
      <div class="pwa__col">
        <div class="pwa__row">
          <img :src="iconPreview" alt="" class="pwa__icon" width="64" height="64" />
          <div class="pwa__text"><strong>Icon app</strong><small>Ảnh vuông PNG/JPG, nên 1024×1024 px. Nền trong suốt sẽ thành nền trắng.</small></div>
        </div>
        <div class="pwa__actions">
          <label class="st-btn st-btn--primary">{{ app?.icon_url ? "Đổi icon" : "Tải icon lên" }}<input type="file" accept="image/png,image/jpeg,.heic,.heif" :disabled="!manage || busy" @change="upload('icon', $event)" /></label>
          <button v-if="app?.icon_url" type="button" class="st-btn" :disabled="!manage || busy" @click="remove('icon')">Về mặc định</button>
        </div>

        <div class="pwa__row">
          <div class="pwa__thumb" :style="{ background: ground }"><img v-if="splashImage" :src="splashImage" alt="" /></div>
          <div class="pwa__text"><strong>Ảnh màn hình mở app</strong><small>Logo nền trong suốt (PNG) hoặc một tấm ảnh dọc. Chưa có thì dùng icon.</small></div>
        </div>
        <div class="pwa__actions">
          <label class="st-btn st-btn--primary">{{ app?.splash_url ? "Đổi ảnh" : "Tải ảnh lên" }}<input type="file" accept="image/png,image/jpeg,.heic,.heif" :disabled="!manage || busy" @change="upload('splash', $event)" /></label>
          <button v-if="app?.splash_url" type="button" class="st-btn" :disabled="!manage || busy" @click="remove('splash')">Gỡ</button>
        </div>

        <label class="pwa__field"><span>Cỡ ảnh: {{ form.splash_size }}% bề ngang màn hình</span>
          <input v-model.number="form.splash_size" type="range" min="20" max="100" step="5" :disabled="!manage" />
        </label>
        <label class="pwa__field"><span>Tên dưới icon (tối đa 12 ký tự)</span>
          <Input v-model="form.short_name" :placeholder="productName.slice(0, 12)" maxlength="12" :disabled="!manage" />
        </label>
        <div class="pwa__actions"><Button type="button" :disabled="!manage || busy" @click="save">Lưu</Button></div>
      </div>

      <div class="pwa__preview" aria-label="Xem trước">
        <div class="pwa__phone pwa__phone--home">
          <span class="pwa__app"><img :src="iconPreview" alt="" /><small>{{ nameUnderIcon }}</small></span>
        </div>
        <div class="pwa__phone" :style="{ background: ground }">
          <img v-if="splashImage" :src="splashImage" alt="" :style="{ width: `${app?.splash_url ? form.splash_size : 28}%` }" />
          <img v-else src="/pwa/mark.png" alt="" style="width: 60%" />
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.pwa__note { margin: 0; font-size: .82rem; line-height: 1.5; color: var(--hub-muted, var(--color-body-subtle)); }
.pwa__grid { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 20px; align-items: start; }
.pwa__col { display: grid; gap: 10px; min-width: 0; }
.pwa__row { display: flex; align-items: center; gap: 12px; }
.pwa__icon { width: 64px; height: 64px; border-radius: 15px; box-shadow: 0 2px 8px rgba(0, 0, 0, .15); flex-shrink: 0; }
.pwa__thumb { width: 64px; height: 64px; border-radius: 12px; display: grid; place-items: center; overflow: hidden; flex-shrink: 0; border: 1px solid var(--hub-line, var(--color-border-default)); }
.pwa__thumb img { max-width: 80%; max-height: 80%; object-fit: contain; }
.pwa__text { display: grid; gap: 2px; min-width: 0; }
.pwa__text strong { font-size: .9rem; }
.pwa__text small { font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pwa__actions { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 4px; }
.pwa__field { display: grid; gap: 6px; font-size: .84rem; }
.pwa__field input[type="range"] { accent-color: var(--hub-accent, #6d4aff); }
.pwa__preview { display: flex; gap: 12px; }
.pwa__phone { position: relative; width: 120px; height: 250px; border-radius: 22px; border: 4px solid #1f2430; overflow: hidden; display: grid; place-items: center; }
.pwa__phone img { display: block; max-height: 85%; object-fit: contain; }
.pwa__phone--home { background: linear-gradient(160deg, #5b6cff, #a960ee 60%, #ff8a65); align-content: start; justify-items: start; padding: 24px 14px; }
.pwa__app { display: grid; justify-items: center; gap: 4px; width: 46px; }
.pwa__app img { width: 46px; height: 46px; border-radius: 11px; }
.pwa__app small { font-size: 9px; color: #fff; white-space: nowrap; text-shadow: 0 1px 2px rgba(0, 0, 0, .4); }
@media (max-width: 760px) { .pwa__grid { grid-template-columns: minmax(0, 1fr); } .pwa__preview { justify-content: center; } }
</style>
