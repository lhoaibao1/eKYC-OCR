<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowDown, ArrowUp, Eye, ImagePlus, Plus, Save, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Cài đặt → Banner thông báo (owner, 2026-10-26): the slider that greets people coming back after a while
// (components/layout/PromoBanners.vue) — which banners (picture, title, where a tap goes, on/off, optional dates) and
// how long someone must have been away before it shows again. Backend: promo_banners.go.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Banner = { id: string; image_url: string; title: string; link: string; active: boolean; start?: string; end?: string }
type Config = { every_hours: number; items: Banner[] }

const client = useQueryClient()
const query = useQuery({ queryKey: ["/api/v1/tenant/promo-banners", "all"], queryFn: () => api<{ data: Config }>("/api/v1/tenant/promo-banners?all=1") })
const draft = ref<Config>({ every_hours: 24, items: [] })
watch(() => query.data.value?.data, (d) => { if (d) draft.value = JSON.parse(JSON.stringify(d)) }, { immediate: true })
const dirty = computed(() => JSON.stringify(draft.value) !== JSON.stringify(query.data.value?.data ?? null))
const choices = [[1, "1 giờ"], [3, "3 giờ"], [6, "6 giờ"], [12, "12 giờ"], [24, "1 ngày"], [48, "2 ngày"], [72, "3 ngày"], [168, "7 ngày"]] as const

const uploading = ref("")
async function upload(file: File): Promise<string> {
  const form = new FormData()
  form.append("file", file)
  const res = await api<{ data: { url: string } }>("/api/v1/tenant/promo-banners/image", { method: "POST", body: form })
  return res.data.url
}
function pickFile(then: (f: File) => void) {
  const input = document.createElement("input")
  input.type = "file"
  // GIF too (owner, 2026-11-02: "banner k cho up file gif?"): the server keeps it animated, up to 8 MB.
  input.accept = "image/png,image/jpeg,image/gif"
  input.onchange = () => { const f = input.files?.[0]; if (f) then(f) }
  input.click()
}
function add() {
  if (draft.value.items.length >= 12) return toast({ tone: "error", title: "Tối đa 12 banner" })
  pickFile(async (f) => {
    uploading.value = "new"
    try {
      const url = await upload(f)
      draft.value.items.push({ id: "", image_url: url, title: "", link: "", active: true })
    } catch (err) {
      toast({ tone: "error", title: errorMessage(err, "Không tải được ảnh") })
    } finally {
      uploading.value = ""
    }
  })
}
function replace(b: Banner, i: number) {
  pickFile(async (f) => {
    uploading.value = String(i)
    try {
      b.image_url = await upload(f)
    } catch (err) {
      toast({ tone: "error", title: errorMessage(err, "Không tải được ảnh") })
    } finally {
      uploading.value = ""
    }
  })
}
function move(i: number, step: number) {
  const items = draft.value.items
  const j = i + step
  if (j < 0 || j >= items.length) return
  ;[items[i], items[j]] = [items[j]!, items[i]!]
}
async function remove(i: number) {
  if (await askConfirm({ kind: "danger", title: "Xóa banner này?", ok: "Xóa" })) draft.value.items.splice(i, 1)
}
const saving = ref(false)
async function save() {
  saving.value = true
  try {
    const res = await api<{ data: Config }>("/api/v1/tenant/promo-banners", { method: "PUT", body: draft.value })
    client.setQueryData(["/api/v1/tenant/promo-banners", "all"], res)
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/promo-banners"] })
    toast({ tone: "success", title: "Đã lưu banner" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
function preview() {
  const items = draft.value.items.filter((b) => b.active && b.image_url)
  if (!items.length) return toast({ tone: "error", title: "Chưa có banner nào đang bật" })
  window.dispatchEvent(new CustomEvent("hub-promo-preview", { detail: items }))
}
</script>

<template>
  <div class="pb">
    <div class="pb__top">
      <div>
        <NuxtLink to="/setting" class="pb__back">← Cài đặt</NuxtLink>
        <h1>Banner thông báo</h1>
        <p>Slider giới thiệu camp hot. Không hiện mỗi lần tải lại — chỉ hiện khi người dùng quay lại sau một thời gian. Bấm vào banner sẽ mở link bạn đặt.</p>
      </div>
      <div class="pb__acts">
        <Button type="button" variant="outline" @click="preview"><Eye :size="15" /> Xem thử</Button>
        <Button type="button" :disabled="!dirty || saving" @click="save"><Save :size="15" /> Lưu</Button>
      </div>
    </div>

    <section class="nova-card pb__freq">
      <b>Hiện khi người dùng không mở app trong</b>
      <div class="pb__chips">
        <button v-for="[h, l] in choices" :key="h" type="button" :aria-pressed="draft.every_hours === h" @click="draft.every_hours = h">{{ l }}</button>
      </div>
    </section>

    <LoadingState v-if="query.isPending.value" />
    <section v-for="(b, i) in draft.items" v-else :key="b.id || `n${i}`" class="nova-card pb__item" :class="{ 'pb__item--off': !b.active }">
      <button type="button" class="pb__img" :title="'Đổi ảnh'" @click="replace(b, i)">
        <img v-if="b.image_url" :src="b.image_url" alt="" />
        <span><ImagePlus :size="16" /> {{ uploading === String(i) ? "Đang tải…" : "Đổi ảnh" }}</span>
      </button>
      <div class="pb__fields">
        <label><span>Tiêu đề (hiện trên ảnh, có thể để trống)</span><input v-model="b.title" type="text" maxlength="120" placeholder="Ví dụ: TinVay hoa hồng x2 tuần này" /></label>
        <label><span>Bấm vào mở link — trong app (/campaigns/…) hoặc https://…</span><input v-model="b.link" type="text" maxlength="500" placeholder="/campaigns/TINVAY" /></label>
        <div class="pb__row">
          <label><span>Từ ngày</span><input v-model="b.start" type="date" /></label>
          <label><span>Đến ngày</span><input v-model="b.end" type="date" /></label>
          <label class="pb__on"><input v-model="b.active" type="checkbox" /> Đang bật</label>
        </div>
      </div>
      <div class="pb__side">
        <button type="button" aria-label="Lên" :disabled="i === 0" @click="move(i, -1)"><ArrowUp :size="16" /></button>
        <button type="button" aria-label="Xuống" :disabled="i === draft.items.length - 1" @click="move(i, 1)"><ArrowDown :size="16" /></button>
        <button type="button" aria-label="Xóa" class="pb__del" @click="remove(i)"><Trash2 :size="16" /></button>
      </div>
    </section>
    <button type="button" class="pb__add" :disabled="uploading === 'new'" @click="add"><Plus :size="18" /> {{ uploading === "new" ? "Đang tải ảnh…" : "Thêm banner (chọn ảnh)" }}</button>
  </div>
</template>

<style scoped>
.pb { display: grid; gap: 14px; max-width: 980px; }
.pb__top { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 12px; }
.pb__back { font-size: .85rem; color: var(--hub-muted, #6b7280); text-decoration: none; }
.pb__top h1 { margin: 4px 0 0; font-size: 1.4rem; font-weight: 700; color: var(--hub-text, inherit) !important; }
.pb__top p { margin: 4px 0 0; max-width: 640px; font-size: .9rem; color: var(--hub-muted, #6b7280); }
.pb__acts { display: flex; gap: 8px; }
.pb__freq { display: grid; gap: 10px; }
.pb__chips { display: flex; flex-wrap: wrap; gap: 6px; }
.pb__chips button { height: 34px; padding: 0 14px; border-radius: 999px; border: 1px solid var(--hub-line, #e5e7eb); background: transparent; color: inherit; font: inherit; font-size: .86rem; font-weight: 600; cursor: pointer; }
.pb__chips button[aria-pressed="true"] { background: var(--hub-accent, #6d4aff) !important; border-color: transparent; color: #fff !important; }
.pb__item { display: grid; grid-template-columns: 220px minmax(0, 1fr) auto; gap: 14px; align-items: start; }
.pb__item--off { opacity: .6; }
.pb__img { position: relative; display: block; width: 100%; aspect-ratio: 4 / 5; padding: 0; overflow: hidden; border: 1px dashed var(--hub-line, #d1d5db); border-radius: 14px; background: color-mix(in srgb, currentColor 4%, transparent); cursor: pointer; }
.pb__img img { width: 100%; height: 100%; object-fit: cover; }
.pb__img span { position: absolute; left: 8px; bottom: 8px; display: inline-flex; align-items: center; gap: 4px; padding: 4px 8px; border-radius: 8px; background: rgba(0, 0, 0, .6); color: #fff; font-size: .78rem; }
.pb__fields { display: grid; gap: 10px; }
.pb__fields label { display: grid; gap: 4px; font-size: .8rem; color: var(--hub-muted, #6b7280); }
.pb__fields input[type="text"], .pb__fields input[type="date"] { height: 38px; padding: 0 10px; border-radius: 10px; border: 1px solid var(--hub-line, #d1d5db); background: transparent; color: var(--hub-text, inherit); font: inherit; font-size: .9rem; }
.pb__row { display: flex; flex-wrap: wrap; gap: 10px; align-items: end; }
.pb__on { display: flex !important; flex-direction: row; align-items: center; gap: 6px; height: 38px; font-weight: 600; color: var(--hub-text, inherit) !important; }
.pb__side { display: grid; gap: 6px; }
.pb__side button { display: grid; place-items: center; width: 34px; height: 34px; border: 1px solid var(--hub-line, #e5e7eb); border-radius: 10px; background: transparent; color: inherit; cursor: pointer; }
.pb__side button:disabled { opacity: .35; }
.pb__del { color: #dc2626 !important; }
.pb__add { display: flex; align-items: center; justify-content: center; gap: 8px; height: 52px; border: 1.5px dashed var(--hub-line, #d1d5db); border-radius: 14px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-weight: 700; cursor: pointer; }
@media (max-width: 767px) { .pb { padding: 16px; } .pb__item { grid-template-columns: minmax(0, 1fr); } .pb__img { aspect-ratio: 16 / 9; } .pb__side { grid-auto-flow: column; justify-content: end; } }
</style>
