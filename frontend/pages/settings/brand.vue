<script setup lang="ts">
import { applyAppearance, saveAppearance, setLogoSizes, useAppearance } from "~/composables/useAppearance"
import { normalizeImage } from "~/lib/image/normalize"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useQueryClient } from "@tanstack/vue-query"
import { Image as ImageIcon, Moon, Sun } from "lucide-vue-next"
import AppPwaSettings from "~/components/layout/AppPwaSettings.vue"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { can } = useAccess()
const look = useAppearance()
const client = useQueryClient()
const busy = ref(false)
const message = ref("")
const form = reactive({ product_name: "", browser_title: "", tagline: "", sidebar_title: "", accent: "" })
const row = computed(() => look.data.value?.data)
const manage = computed(() => can("settings.manage"))
const smallAssets = computed(() => [
  { kind: "logo", title: "Logo chung", text: "Dùng khi chưa có logo sidebar", url: row.value?.logo_url || "", accept: "image/*,.heic,.heif" },
  { kind: "topbar", title: "Logo topbar", text: "Thanh trên cùng", url: row.value?.topbar_logo_url || "", accept: "image/*,.heic,.heif" },
  { kind: "favicon", title: "Favicon", text: "Icon tab trình duyệt", url: row.value?.favicon_url || "", accept: "image/*,.ico" },
])
const logoSlots = computed(() => [
  {
    title: "Logo khi bung", hint: "Ảnh ngang trên sidebar mở", mark: false,
    variants: [
      { kind: "sidebar", tone: "light", url: row.value?.sidebar_logo_url || "" },
      { kind: "sidebar_dark", tone: "dark", url: row.value?.sidebar_logo_dark_url || "" },
    ],
  },
  {
    title: "Logo khi thu", hint: "Icon vuông khi sidebar đóng", mark: true,
    variants: [
      { kind: "mark", tone: "light", url: row.value?.sidebar_mark_url || "" },
      { kind: "mark_dark", tone: "dark", url: row.value?.sidebar_mark_dark_url || "" },
    ],
  },
])
watch(row, (value) => {
  if (!value) return
  form.product_name = value.product_name
  form.browser_title = value.browser_title
  form.tagline = value.tagline
  form.sidebar_title = value.sidebar_title
  form.accent = value.accent
}, { immediate: true })

async function save() {
  busy.value = true
  message.value = ""
  try {
    await saveAppearance({ ...form })
    message.value = "Đã lưu."
  } catch (err) {
    message.value = errorMessage(err, "Không lưu được")
  } finally {
    busy.value = false
  }
}

// Logo sizes: percent of the logo cell, previewed live on the sidebar.
const sizeSliders = [
  { key: "wide", label: "Logo khi sidebar bung", hint: "So với chiều cao ô logo · trên 100% là phóng to tràn ô", max: 160 },
  { key: "mark", label: "Logo khi sidebar thu", hint: "So với ô vuông của thanh icon", max: 140 },
] as const
const sizes = reactive({ wide: 100, mark: 100 })
watch(() => look.data.value?.data.logo_sizes, (v) => { if (v) Object.assign(sizes, v) }, { immediate: true })
function previewSizes() {
  setLogoSizes(sizes.wide, sizes.mark)
}
const sizeBusy = ref(false)
async function saveSizes() {
  sizeBusy.value = true
  try {
    await saveAppearance({ logo_sizes: { wide: sizes.wide, mark: sizes.mark } })
    toast({ tone: "success", title: "Đã lưu cỡ logo" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    sizeBusy.value = false
  }
}
onBeforeUnmount(() => applyAppearance(look.data.value?.data))

// A new favicon shows in this tab at once; other tabs and devices get it on their next load (the page's icon address
// carries a version of the setting, server/plugins/share-meta.ts).
function refreshTabIcon() {
  const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (link) link.href = `/api/v1/pwa/favicon?v=${Date.now()}`
}
async function upload(kind: string, event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  busy.value = true
  message.value = ""
  try {
    const body = new FormData()
    body.set("kind", kind)
    body.set("file", await normalizeImage(file))
    const res = await fetch("/api/v1/tenant/appearance/asset", { method: "POST", credentials: "include", body })
    const payload = await res.json()
    if (!res.ok) throw new Error(payload?.error?.message || "Không tải được ảnh")
    client.setQueryData(["appearance"], payload)
    if (kind === "favicon") refreshTabIcon()
    message.value = "Đã cập nhật ảnh."
  } catch (err) {
    message.value = errorMessage(err, "Không tải được ảnh")
  } finally {
    busy.value = false
    input.value = ""
  }
}

async function clearAsset(kind: string) {
  busy.value = true
  message.value = ""
  try {
    const res = await fetch(`/api/v1/tenant/appearance/asset?kind=${encodeURIComponent(kind)}`, { method: "DELETE", credentials: "include" })
    const payload = await res.json()
    if (!res.ok) throw new Error(payload?.error?.message || "Không gỡ được ảnh")
    client.setQueryData(["appearance"], payload)
    if (kind === "favicon") refreshTabIcon()
    message.value = "Đã gỡ ảnh."
  } catch (err) {
    message.value = errorMessage(err, "Không gỡ được ảnh")
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="st-page">
    <PhoneHead title="Thương hiệu & logo" />
    <div class="st-top">
      <div>
        <NuxtLink to="/setting" class="st-back">← Cài đặt</NuxtLink>
        <h1>Thương hiệu &amp; logo</h1>
        <p class="st-desc">Tên sản phẩm, màu nhấn, logo sáng/tối, favicon, icon và màn hình mở app điện thoại.</p>
      </div>
    </div>

    <div class="st-layout">
      <div class="st-main">
        <form class="nova-card st-card" @submit.prevent="save">
          <header class="st-card__head">
            <h2>Thông tin</h2>
            <div class="st-save">
              <span v-if="message" class="st-msg">{{ message }}</span>
              <Button type="submit" size="sm" :disabled="busy || !manage">Lưu</Button>
            </div>
          </header>
          <div class="st-fields">
            <Field label="Tên sản phẩm"><Input v-model="form.product_name" :disabled="!manage" /></Field>
            <Field label="Tiêu đề trình duyệt"><Input v-model="form.browser_title" :disabled="!manage" /></Field>
            <Field label="Tên trên sidebar"><Input v-model="form.sidebar_title" placeholder="Để trống nếu chỉ dùng logo" :disabled="!manage" /></Field>
            <Field label="Màu nhấn">
              <div class="st-color">
                <input :value="form.accent || '#6d4aff'" type="color" :disabled="!manage" aria-label="Chọn màu nhấn" @input="form.accent = ($event.target as HTMLInputElement).value" />
                <Input v-model="form.accent" placeholder="#6d4aff" :disabled="!manage" />
              </div>
            </Field>
            <Field label="Tagline" class="st-span"><Input v-model="form.tagline" :disabled="!manage" /></Field>
          </div>
        </form>

        <section class="nova-card st-card">
          <header class="st-card__head">
            <h2>Logo sidebar</h2>
            <span class="st-note">PNG nền trong suốt, tối đa 5 MB — ảnh lớn tự thu nhỏ</span>
          </header>
          <div class="logo-grid">
            <span />
            <span class="logo-grid__col"><Sun :size="14" /> Chế độ sáng</span>
            <span class="logo-grid__col"><Moon :size="14" /> Chế độ tối</span>
            <template v-for="slot in logoSlots" :key="slot.title">
              <span class="logo-grid__row"><strong>{{ slot.title }}</strong><small>{{ slot.hint }}</small></span>
              <div v-for="v in slot.variants" :key="v.kind" class="logo-cell" :class="`logo-cell--${v.tone}`">
                <div class="logo-cell__preview" :class="{ 'logo-cell__preview--mark': slot.mark }">
                  <img v-if="v.url" :src="v.url" alt="" />
                  <span v-else class="logo-cell__empty">{{ v.tone === "dark" ? "Chưa có, dùng bản sáng" : "Chưa có ảnh" }}</span>
                </div>
                <div class="logo-cell__actions">
                  <label class="st-btn st-btn--primary">Đổi ảnh<input type="file" accept="image/*,.heic,.heif" :disabled="!manage || busy" @change="upload(v.kind, $event)" /></label>
                  <button v-if="v.url" type="button" class="st-btn" :disabled="busy || !manage" @click="clearAsset(v.kind)">Gỡ</button>
                </div>
              </div>
            </template>
          </div>
        </section>

        <section class="nova-card st-card">
          <header class="st-card__head">
            <h2>Cỡ logo</h2>
            <span class="st-note">Kéo để xem ngay trên sidebar, bấm Lưu để giữ</span>
          </header>
          <div class="st-sizes">
            <label v-for="s in sizeSliders" :key="s.key" class="st-size">
              <span><b>{{ s.label }}</b><small>{{ s.hint }}</small></span>
              <input v-model.number="sizes[s.key]" type="range" min="40" :max="s.max" step="1" :disabled="!manage" @input="previewSizes" />
              <output>{{ sizes[s.key] }}%</output>
            </label>
          </div>
          <div class="st-save">
            <Button type="button" :disabled="!manage || sizeBusy" @click="saveSizes">{{ "Lưu cỡ logo" }}</Button>
            <button type="button" class="st-btn" :disabled="!manage" @click="sizes.wide = 100; sizes.mark = 100; previewSizes()">Về mặc định</button>
          </div>
        </section>

        <AppPwaSettings />

        <section class="nova-card st-card">
          <header class="st-card__head"><h2>Ảnh khác</h2></header>
          <div class="st-assets">
            <div v-for="a in smallAssets" :key="a.kind" class="st-asset">
              <div class="st-asset__img">
                <img v-if="a.url" :src="a.url" alt="" />
                <ImageIcon v-else :size="20" />
              </div>
              <div class="st-asset__text"><strong>{{ a.title }}</strong><small>{{ a.text }}</small></div>
              <div class="st-asset__actions">
                <label class="st-btn st-btn--primary">{{ a.url ? "Đổi" : "Tải lên" }}<input type="file" :accept="a.accept" :disabled="!manage || busy" @change="upload(a.kind, $event)" /></label>
                <button v-if="a.url" type="button" class="st-btn" :disabled="busy || !manage" @click="clearAsset(a.kind)">Gỡ</button>
              </div>
            </div>
          </div>
        </section>
      </div>

    </div>
  </div>
</template>
<style scoped>
.st-page { display: grid; gap: 16px; }
.st-back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.st-eyebrow { margin: 0; font-size: .72rem; font-weight: 600; letter-spacing: .08em; text-transform: uppercase; color: var(--hub-muted, var(--color-body-subtle)); }
.st-top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.st-desc { margin: 6px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.st-layout { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; align-items: start; }
.st-sizes { display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 12px 24px; }
.st-size { display: grid; grid-template-columns: minmax(0, 1fr) 42px; grid-template-areas: "t t" "r o"; gap: 6px 10px; align-items: center; }
.st-size > span { grid-area: t; display: grid; gap: 2px; }
.st-size small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .78rem; }
.st-size input { grid-area: r; width: 100%; accent-color: var(--hub-accent, #6d4aff); }
.st-size output { grid-area: o; font-variant-numeric: tabular-nums; text-align: right; font-size: .88rem; }
.st-main { display: grid; gap: 16px; min-width: 0; }
.st-card { display: grid; gap: 14px; }
.st-card__head { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.st-card__head h2 { margin: 0; font-size: 1rem; font-weight: 600; }
.st-note, .st-msg { color: var(--hub-muted, var(--color-body-subtle)); font-size: .8rem; }
.st-save { display: flex; align-items: center; gap: 10px; }
.st-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 16px; }
.st-span { grid-column: 1 / -1; }
.st-color { display: flex; gap: 8px; align-items: center; }
.st-color input[type="color"] { flex: none; width: 38px; height: 36px; padding: 0; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 8px; background: none; cursor: pointer; }
.st-btn {
  position: relative; display: inline-flex; align-items: center; justify-content: center; height: 30px; padding: 0 12px; border-radius: 8px; cursor: pointer;
  font-size: .8rem; font-weight: 500; color: inherit; background: transparent; border: 1px solid var(--hub-line, var(--color-border-default));
  transition: border-color .15s ease, background-color .15s ease;
}
.st-btn:hover:not(:disabled) { border-color: var(--hub-accent, var(--color-brand)); }
.st-btn--primary { border-color: transparent; background: var(--hub-accent, var(--color-brand)); color: #fff; }
.st-btn--primary:hover { filter: brightness(1.08); }
.st-btn input { position: absolute; width: 1px; height: 1px; overflow: hidden; opacity: 0; }
.logo-grid { display: grid; grid-template-columns: 9rem minmax(0, 1fr) minmax(0, 1fr); gap: 10px; }
.logo-grid__col { display: flex; align-items: center; gap: 6px; font-size: .78rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.logo-grid__row { display: flex; flex-direction: column; justify-content: center; gap: 2px; }
.logo-grid__row strong { font-size: .88rem; }
.logo-grid__row small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .76rem; }
.logo-cell { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: 10px; padding: 8px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 12px; }
.logo-cell__preview { display: flex; align-items: center; justify-content: center; height: 64px; padding: 6px; border-radius: 8px; overflow: hidden; }
.logo-cell--light .logo-cell__preview { background: #fff; border: 1px solid #e6e8f0; }
.logo-cell--dark .logo-cell__preview { background: #10142a; }
.logo-cell__preview img { display: block; max-width: 100%; max-height: 52px; width: auto; height: auto; object-fit: contain; }
.logo-cell__empty { font-size: .74rem; color: #8a90a8; text-align: center; }
.logo-cell__actions { display: grid; gap: 6px; }
.st-assets { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; }
.st-asset { display: grid; grid-template-columns: 44px minmax(0, 1fr); grid-template-rows: auto auto; gap: 8px 10px; padding: 10px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 12px; }
.st-asset__img { display: grid; place-items: center; width: 44px; height: 44px; border-radius: 10px; background: #fff; border: 1px solid #e6e8f0; color: #8a90a8; overflow: hidden; }
.st-asset__img img { display: block; max-width: 40px; max-height: 40px; object-fit: contain; }
.st-asset__text { display: grid; align-content: center; min-width: 0; }
.st-asset__text strong { font-size: .86rem; }
.st-asset__text small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .74rem; }
.st-asset__actions { grid-column: 1 / -1; display: flex; gap: 6px; }
@media (max-width: 760px) { .st-fields, .st-assets { grid-template-columns: minmax(0, 1fr); } .logo-grid { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } .logo-grid > span:first-child, .logo-grid__row { grid-column: 1 / -1; } }
</style>
