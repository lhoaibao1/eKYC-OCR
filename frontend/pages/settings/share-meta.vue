<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ImagePlus, Plus, Save, Trash2, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Cài đặt → Chia sẻ link (SEO) (owner, 2026-10-27): what a link to the app shows when pasted in Zalo / Facebook /
// Messenger — the site's default title, description and picture, campaign links showing the campaign, and any link
// given its own. Backend: share_meta.go; the web server puts the tags in the page (server/plugins/share-meta.ts).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Page = { path: string; title: string; description: string; image_url: string }
type Config = { title: string; description: string; image_url: string; campaigns: boolean; pages: Page[] }

const client = useQueryClient()
const query = useQuery({ queryKey: ["/api/v1/tenant/share-meta/settings"], queryFn: () => api<{ data: Config }>("/api/v1/tenant/share-meta/settings") })
const draft = ref<Config>({ title: "", description: "", image_url: "", campaigns: true, pages: [] })
watch(() => query.data.value?.data, (d) => { if (d) draft.value = JSON.parse(JSON.stringify(d)) }, { immediate: true })
const dirty = computed(() => JSON.stringify(draft.value) !== JSON.stringify(query.data.value?.data ?? null))
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: { id: string; name: string; slug?: string }[] }>("/api/v1/campaigns") })

const uploading = ref("")
function pickImage(key: string, set: (url: string) => void) {
  const input = document.createElement("input")
  input.type = "file"
  input.accept = "image/png,image/jpeg,image/webp"
  input.onchange = async () => {
    const f = input.files?.[0]
    if (!f) return
    uploading.value = key
    try {
      const form = new FormData()
      form.append("file", f)
      const res = await api<{ data: { url: string } }>("/api/v1/tenant/share-meta/image", { method: "POST", body: form })
      set(res.data.url)
    } catch (err) {
      toast({ tone: "error", title: errorMessage(err, "Không tải được ảnh") })
    } finally {
      uploading.value = ""
    }
  }
  input.click()
}
function addPage(path = "") {
  if (draft.value.pages.length >= 100) return toast({ tone: "error", title: "Tối đa 100 link" })
  draft.value.pages.push({ path, title: "", description: "", image_url: "" })
}
const pickCampaign = ref("")
watch(pickCampaign, (v) => {
  if (!v) return
  const path = `/campaigns/${v}`
  if (draft.value.pages.some((p) => p.path.toLowerCase() === path.toLowerCase())) toast({ tone: "error", title: "Link này đã có trong danh sách" })
  else addPage(path)
  nextTick(() => (pickCampaign.value = ""))
})
const campaignOptions = computed(() => (campaigns.data.value?.data ?? []).filter((c) => c.slug).map((c) => ({ value: String(c.slug), label: `${c.name} (${c.slug})` })))
async function removePage(i: number) {
  if (await askConfirm({ kind: "delete", title: `Bỏ cài đặt riêng cho ${draft.value.pages[i]?.path || "link này"}?`, ok: "Bỏ" })) draft.value.pages.splice(i, 1)
}
const saving = ref(false)
async function save() {
  saving.value = true
  try {
    const res = await api<{ data: Config }>("/api/v1/tenant/share-meta/settings", { method: "PUT", body: draft.value })
    client.setQueryData(["/api/v1/tenant/share-meta/settings"], res)
    toast({ tone: "success", title: "Đã lưu", description: "Zalo / Facebook có thể giữ ảnh cũ của link đã chia sẻ một thời gian." })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
const site = typeof window !== "undefined" ? window.location.origin : "https://app.3rdvn.io.vn"
</script>

<template>
  <div class="sm">
    <div class="sm__top">
      <div>
        <NuxtLink to="/setting" class="sm__back">← Cài đặt</NuxtLink>
        <h1>Chia sẻ link (SEO)</h1>
        <p>Tiêu đề, mô tả và ảnh hiện ra khi dán link app lên Zalo, Facebook, Messenger. Ảnh đẹp nhất cỡ 1200 × 630.</p>
      </div>
      <Button type="button" :disabled="!dirty || saving" @click="save"><Save :size="15" /> Lưu</Button>
    </div>

    <LoadingState v-if="query.isPending.value" />
    <template v-else>
      <section class="nova-card sm__card">
        <h2>Mặc định cho mọi link</h2>
        <div class="sm__row">
          <button type="button" class="sm__img" title="Đổi ảnh" @click="pickImage('default', (u) => (draft.image_url = u))">
            <img v-if="draft.image_url" :src="draft.image_url" alt="" />
            <span><ImagePlus :size="15" /> {{ uploading === "default" ? "Đang tải…" : "Đổi ảnh" }}</span>
          </button>
          <div class="sm__fields">
            <label><span>Tiêu đề</span><input v-model="draft.title" type="text" maxlength="120" /></label>
            <label><span>Mô tả</span><textarea v-model="draft.description" rows="3" maxlength="300" /></label>
          </div>
          <div class="sm__preview" aria-label="Xem trước">
            <img v-if="draft.image_url" :src="draft.image_url" alt="" />
            <div><small>{{ site.replace(/^https?:\/\//, "") }}</small><b>{{ draft.title }}</b><p>{{ draft.description }}</p></div>
          </div>
        </div>
      </section>

      <section class="nova-card sm__card">
        <label class="sm__switch"><input v-model="draft.campaigns" type="checkbox" /> <span><b>Link chiến dịch tự hiện thông tin chiến dịch</b><small>Tên chiến dịch, hoa hồng theo Bảng hoa hồng, ngành, đoạn giới thiệu và ảnh banner đầu tiên. Đặt riêng bên dưới thì theo phần đặt riêng.</small></span></label>
      </section>

      <section class="nova-card sm__card">
        <header class="sm__head">
          <h2>Đặt riêng cho từng link</h2>
          <div class="sm__adds">
            <Select v-model="pickCampaign" :options="campaignOptions" placeholder="+ Link chiến dịch…" />
            <button type="button" class="sm__add" @click="addPage('/')"><Plus :size="15" /> Link khác</button>
          </div>
        </header>
        <p v-if="!draft.pages.length" class="sm__muted">Chưa đặt riêng link nào. Ô nào để trống thì dùng thông tin tự động / mặc định.</p>
        <div v-for="(p, i) in draft.pages" :key="i" class="sm__page">
          <button type="button" class="sm__img sm__img--sm" title="Đổi ảnh" @click="pickImage(`p${i}`, (u) => (p.image_url = u))">
            <img v-if="p.image_url" :src="p.image_url" alt="" />
            <span><ImagePlus :size="14" /> {{ uploading === `p${i}` ? "…" : "Ảnh" }}</span>
          </button>
          <div class="sm__fields">
            <label><span>Link (đường dẫn trong app)</span><input v-model="p.path" type="text" spellcheck="false" placeholder="/campaigns/TINVAY" /></label>
            <label><span>Tiêu đề</span><input v-model="p.title" type="text" maxlength="120" placeholder="Để trống = tự động" /></label>
            <label><span>Mô tả</span><input v-model="p.description" type="text" maxlength="300" placeholder="Để trống = tự động" /></label>
          </div>
          <div class="sm__side">
            <button v-if="p.image_url" type="button" aria-label="Bỏ ảnh" title="Bỏ ảnh" @click="p.image_url = ''"><X :size="15" /></button>
            <button type="button" aria-label="Xóa" class="sm__del" @click="removePage(i)"><Trash2 :size="15" /></button>
          </div>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.sm { display: grid; gap: 14px; max-width: 1080px; }
.sm__top { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 12px; }
.sm__back { font-size: .85rem; color: var(--hub-muted, #6b7280); text-decoration: none; }
.sm__top h1 { margin: 4px 0 0; font-size: 1.4rem; font-weight: 700; color: var(--hub-text, inherit) !important; }
.sm__top p, .sm__muted { margin: 4px 0 0; font-size: .9rem; color: var(--hub-muted, #6b7280); }
.sm__card { display: grid; gap: 12px; }
.sm__card h2 { margin: 0; font-size: 1.05rem; font-weight: 650; color: inherit; }
.sm__row { display: grid; grid-template-columns: 240px minmax(0, 1fr) 300px; gap: 16px; align-items: start; }
.sm__img { position: relative; display: block; width: 100%; aspect-ratio: 1200 / 630; padding: 0; overflow: hidden; border: 1px dashed var(--hub-line, #d1d5db); border-radius: 12px; background: color-mix(in srgb, currentColor 4%, transparent); cursor: pointer; }
.sm__img img { width: 100%; height: 100%; object-fit: cover; }
.sm__img span { position: absolute; left: 6px; bottom: 6px; display: inline-flex; align-items: center; gap: 4px; padding: 3px 8px; border-radius: 8px; background: rgba(0, 0, 0, .6); color: #fff; font-size: .75rem; }
.sm__img--sm { width: 150px; }
.sm__fields { display: grid; gap: 10px; min-width: 0; }
.sm__fields label { display: grid; gap: 4px; font-size: .8rem; color: var(--hub-muted, #6b7280); }
.sm__fields input, .sm__fields textarea { width: 100%; padding: 8px 10px; border-radius: 10px; border: 1px solid var(--hub-line, #d1d5db); background: transparent; color: var(--hub-text, inherit); font: inherit; font-size: .9rem; }
.sm__fields textarea { resize: vertical; }
.sm__preview { overflow: hidden; border: 1px solid var(--hub-line, #e5e7eb); border-radius: 12px; background: color-mix(in srgb, currentColor 3%, transparent); }
.sm__preview img { display: block; width: 100%; aspect-ratio: 1200 / 630; object-fit: cover; }
.sm__preview div { display: grid; gap: 2px; padding: 10px 12px; }
.sm__preview small { font-size: .72rem; color: var(--hub-muted, #6b7280); text-transform: uppercase; }
.sm__preview b { font-size: .9rem; }
.sm__preview p { margin: 0; font-size: .8rem; color: var(--hub-muted, #6b7280); display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.sm__switch { display: flex; gap: 10px; align-items: flex-start; cursor: pointer; }
.sm__switch input { margin-top: 4px; }
.sm__switch span { display: grid; gap: 2px; }
.sm__switch small { color: var(--hub-muted, #6b7280); font-size: .82rem; }
.sm__head { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 10px; }
.sm__adds { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.sm__adds > :first-child { min-width: 240px; }
.sm__add { display: inline-flex; align-items: center; gap: 6px; height: 38px; padding: 0 14px; border: 1px solid var(--hub-line, #d1d5db); border-radius: 999px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .86rem; font-weight: 600; cursor: pointer; }
.sm__page { display: grid; grid-template-columns: 150px minmax(0, 1fr) auto; gap: 14px; align-items: start; padding-top: 12px; border-top: 1px solid var(--hub-line, #e5e7eb); }
.sm__page .sm__fields { grid-template-columns: 1fr 1fr; }
.sm__page .sm__fields label:last-child { grid-column: 1 / -1; }
.sm__side { display: grid; gap: 6px; }
.sm__side button { display: grid; place-items: center; width: 32px; height: 32px; border: 1px solid var(--hub-line, #e5e7eb); border-radius: 10px; background: transparent; color: inherit; cursor: pointer; }
.sm__del { color: #dc2626 !important; }
@media (max-width: 900px) { .sm__row { grid-template-columns: 1fr; } }
@media (max-width: 767px) { .sm { padding: 16px; } .sm__page { grid-template-columns: 1fr; } .sm__page .sm__fields { grid-template-columns: 1fr; } .sm__img--sm { width: 100%; } }
</style>
