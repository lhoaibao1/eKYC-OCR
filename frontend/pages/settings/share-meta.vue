<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Eye, ImagePlus, Plus, Save, Trash2, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Cài đặt → Chia sẻ link (SEO) (owner, 2026-10-27): what a link to the app shows when pasted in Zalo / Facebook /
// Messenger — the site's default title, description and picture, campaign links showing the campaign, and any link
// given its own. Backend: share_meta.go; the web server puts the tags in the page (server/plugins/share-meta.ts).
// Link chiến dịch (owner, 2026-11-08: "Sửa lại thẻ meta SEO khi gửi link chiến dịch đi, cho phép tùy chỉnh trong
// setting"): title / description templates with variables, banner or default picture, a campaign picked from the
// list given its own (by id, so the CODE and the <uuid> link show the same), and a Zalo-like preview drawn by the
// backend from the unsaved draft (POST /share-meta/preview).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Page = { path: string; title: string; description: string; image_url: string }
type Own = { campaign_id: string; title: string; description: string; image_url: string }
type Config = {
  title: string; description: string; image_url: string; campaigns: boolean
  campaign_title: string; campaign_description: string; campaign_image: "banner" | "default"; campaign_overrides: Own[]
  pages: Page[]
}
type Preview = { title: string; description: string; image_url: string }
type Campaign = { id: string; name: string; slug?: string }

const client = useQueryClient()
const query = useQuery({ queryKey: ["/api/v1/tenant/share-meta/settings"], queryFn: () => api<{ data: Config }>("/api/v1/tenant/share-meta/settings") })
const draft = ref<Config>({ title: "", description: "", image_url: "", campaigns: true, campaign_title: "", campaign_description: "", campaign_image: "banner", campaign_overrides: [], pages: [] })
watch(() => query.data.value?.data, (d) => {
  if (!d) return
  const c = JSON.parse(JSON.stringify(d)) as Config
  c.campaign_overrides ??= []
  c.pages ??= []
  draft.value = c
}, { immediate: true })
const dirty = computed(() => JSON.stringify(draft.value) !== JSON.stringify(query.data.value?.data ?? null))
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Campaign[] }>("/api/v1/campaigns") })
const campaignList = computed(() => campaigns.data.value?.data ?? [])
const byId = computed(() => new Map(campaignList.value.map((c) => [c.id, c])))
const campaignLabel = (c: Campaign) => (c.slug ? `${c.name} (${c.slug})` : c.name)

// The variables of the campaign templates (backend shareVarNames).
const vars = [
  { key: "chien_dich", label: "Tên chiến dịch" },
  { key: "ma", label: "Mã" },
  { key: "hoa_hong", label: "Hoa hồng" },
  { key: "nganh", label: "Ngành" },
  { key: "gioi_thieu", label: "Giới thiệu" },
  { key: "doi_tac", label: "Đối tác" },
  { key: "ten_trang", label: "Tên trang" },
]
const titleEl = ref<HTMLInputElement | null>(null)
const descEl = ref<HTMLTextAreaElement | null>(null)
const lastField = ref<"campaign_title" | "campaign_description">("campaign_title")
function insertVar(key: string, field: "campaign_title" | "campaign_description" = lastField.value) {
  const el = field === "campaign_title" ? titleEl.value : descEl.value
  const text = `{${key}}`
  const cur = draft.value[field] ?? ""
  const at = el && document.activeElement === el ? el.selectionStart ?? cur.length : el?.dataset.caret ? Number(el.dataset.caret) : cur.length
  const end = el && document.activeElement === el ? el.selectionEnd ?? at : at
  draft.value[field] = cur.slice(0, at) + text + cur.slice(end)
  nextTick(() => {
    if (!el) return
    el.focus()
    el.setSelectionRange(at + text.length, at + text.length)
  })
}
function keepCaret(e: Event, field: "campaign_title" | "campaign_description") {
  const el = e.target as HTMLInputElement | HTMLTextAreaElement
  el.dataset.caret = String(el.selectionStart ?? "")
  lastField.value = field
}

const uploading = ref("")
function pickImage(key: string, set: (url: string) => void) {
  if (uploading.value) return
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

// Đặt riêng từng chiến dịch: picked from the list, never a typed path.
const addCampaign = ref("")
const addOptions = computed(() => {
  const used = new Set(draft.value.campaign_overrides.map((o) => o.campaign_id))
  return campaignList.value.filter((c) => !used.has(c.id)).map((c) => ({ value: c.id, label: campaignLabel(c) }))
})
watch(addCampaign, (v) => {
  if (!v) return
  if (draft.value.campaign_overrides.length >= 200) toast({ tone: "error", title: "Tối đa 200 chiến dịch đặt riêng" })
  else if (!draft.value.campaign_overrides.some((o) => o.campaign_id === v)) {
    draft.value.campaign_overrides.unshift({ campaign_id: v, title: "", description: "", image_url: "" })
    ownPager.reset()
    previewId.value = v
  }
  nextTick(() => (addCampaign.value = ""))
})
const owns = computed(() => draft.value.campaign_overrides)
const ownPager = usePager(owns, 10)
async function removeOwn(o: Own) {
  const name = byId.value.get(o.campaign_id)?.name || "chiến dịch này"
  if (!(await askConfirm({ kind: "delete", title: `Bỏ cài đặt riêng cho ${name}?`, body: "Link chiến dịch này sẽ theo mẫu chung.", ok: "Bỏ" }))) return
  const i = draft.value.campaign_overrides.indexOf(o)
  if (i >= 0) draft.value.campaign_overrides.splice(i, 1)
}

// Đặt riêng link khác (by path).
function addPage(path = "/") {
  if (draft.value.pages.length >= 100) return toast({ tone: "error", title: "Tối đa 100 link" })
  draft.value.pages.unshift({ path, title: "", description: "", image_url: "" })
  pagePager.reset()
}
const pages = computed(() => draft.value.pages)
const pagePager = usePager(pages, 10)
async function removePage(p: Page) {
  if (!(await askConfirm({ kind: "delete", title: `Bỏ cài đặt riêng cho ${p.path || "link này"}?`, ok: "Bỏ" }))) return
  const i = draft.value.pages.indexOf(p)
  if (i >= 0) draft.value.pages.splice(i, 1)
}

// Xem trước a campaign link: the backend renders the draft by the real rules; the last answer stays while a new one
// is on its way (no loading effect).
const previewId = ref("")
watch(campaignList, (l) => { if (!previewId.value && l.length) previewId.value = l[0]!.id }, { immediate: true })
const previewOptions = computed(() => campaignList.value.map((c) => ({ value: c.id, label: campaignLabel(c) })))
const preview = ref<Preview | null>(null)
const previewError = ref("")
let previewTimer: ReturnType<typeof setTimeout> | undefined
let previewSeq = 0
watch([draft, previewId], () => {
  clearTimeout(previewTimer)
  const c = byId.value.get(previewId.value)
  if (!c || !draft.value.title) return
  previewTimer = setTimeout(async () => {
    const seq = ++previewSeq
    try {
      const res = await api<{ data: Preview }>("/api/v1/tenant/share-meta/preview", { method: "POST", body: { config: draft.value, path: `/campaigns/${c.slug || c.id}` } })
      if (seq !== previewSeq) return
      preview.value = res.data
      previewError.value = ""
    } catch (err) {
      if (seq === previewSeq) previewError.value = errorMessage(err, "Chưa xem trước được")
    }
  }, 350)
}, { deep: true, immediate: true })
onBeforeUnmount(() => clearTimeout(previewTimer))

const saving = ref(false)
async function save() {
  if (!(await askConfirm({ kind: "info", title: "Lưu cài đặt chia sẻ link?", body: "Link đã chia sẻ trước đó trên Zalo / Facebook có thể vẫn hiện thông tin cũ một thời gian.", ok: "Lưu" }))) return
  saving.value = true
  try {
    const res = await api<{ data: Config }>("/api/v1/tenant/share-meta/settings", { method: "PUT", body: draft.value })
    client.setQueryData(["/api/v1/tenant/share-meta/settings"], res)
    toast({ tone: "success", title: "Đã lưu" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
const site = typeof window !== "undefined" ? window.location.origin : "https://app.3rdvn.io.vn"
const phone = usePhone()
const domain = site.replace(/^https?:\/\//, "")
</script>

<template>
  <div class="sm">
    <PhoneHead title="Chia sẻ link (SEO)" />
    <div class="sm__top">
      <div v-if="!phone">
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
          <button type="button" class="sm__img" title="Đổi ảnh" :disabled="!!uploading" @click="pickImage('default', (u) => (draft.image_url = u))">
            <img v-if="draft.image_url" :src="draft.image_url" alt="" />
            <span><ImagePlus :size="15" /> Đổi ảnh</span>
          </button>
          <div class="sm__fields">
            <label><span>Tiêu đề</span><input v-model="draft.title" type="text" maxlength="120" /></label>
            <label><span>Mô tả</span><textarea v-model="draft.description" rows="3" maxlength="300" /></label>
          </div>
          <div class="sm__preview" aria-label="Xem trước">
            <img v-if="draft.image_url" :src="draft.image_url" alt="" />
            <div><small>{{ domain }}</small><b>{{ draft.title }}</b><p>{{ draft.description }}</p></div>
          </div>
        </div>
      </section>

      <section class="nova-card sm__card">
        <h2>Link chiến dịch</h2>
        <label class="sm__switch"><input v-model="draft.campaigns" type="checkbox" /> <span><b>Link chiến dịch tự hiện thông tin chiến dịch</b><small>Theo mẫu bên dưới. Tắt thì link chiến dịch dùng phần mặc định (trừ chiến dịch đặt riêng).</small></span></label>
        <div class="sm__camp" :class="{ 'sm__camp--off': !draft.campaigns }">
          <div class="sm__fields">
            <label><span>Tiêu đề mẫu</span><input ref="titleEl" v-model="draft.campaign_title" type="text" maxlength="200" :disabled="!draft.campaigns" spellcheck="false" @focus="lastField = 'campaign_title'" @blur="keepCaret($event, 'campaign_title')" /></label>
            <div class="sm__chips" role="group" aria-label="Chèn biến vào tiêu đề">
              <button v-for="v in vars" :key="v.key" type="button" :disabled="!draft.campaigns" @mousedown.prevent @click="insertVar(v.key, 'campaign_title')">{{ v.label }}</button>
            </div>
            <label><span>Mô tả mẫu</span><textarea ref="descEl" v-model="draft.campaign_description" rows="3" maxlength="500" :disabled="!draft.campaigns" spellcheck="false" @focus="lastField = 'campaign_description'" @blur="keepCaret($event, 'campaign_description')" /></label>
            <div class="sm__chips" role="group" aria-label="Chèn biến vào mô tả">
              <button v-for="v in vars" :key="v.key" type="button" :disabled="!draft.campaigns" @mousedown.prevent @click="insertVar(v.key, 'campaign_description')">{{ v.label }}</button>
            </div>
            <p class="sm__hint">Bấm một ô để chèn biến, vd. <code>{chien_dich}</code> = tên chiến dịch, <code>{hoa_hong}</code> = hoa hồng theo Bảng hoa hồng, <code>{gioi_thieu}</code> = đoạn giới thiệu (cắt gọn ~150 ký tự). Biến trống thì phần đó cùng dấu ngăn <code>·</code> <code>|</code> <code>-</code> tự bỏ.</p>
            <div class="sm__radio" role="radiogroup" aria-label="Ảnh">
              <span>Ảnh</span>
              <label><input v-model="draft.campaign_image" type="radio" value="banner" :disabled="!draft.campaigns" /> Banner đầu tiên của chiến dịch</label>
              <label><input v-model="draft.campaign_image" type="radio" value="default" :disabled="!draft.campaigns" /> Ảnh mặc định</label>
            </div>
          </div>
          <div class="sm__pv">
            <label class="sm__pvpick"><span>Xem trước với chiến dịch</span><Combobox v-model="previewId" :options="previewOptions" :clearable="false" placeholder="Chọn chiến dịch" /></label>
            <div class="sm__zalo" aria-label="Xem trước thẻ link">
              <img v-if="preview?.image_url" :src="preview.image_url" alt="" />
              <div v-else class="sm__zalo-noimg" />
              <div class="sm__zalo-text">
                <b>{{ preview?.title || draft.title }}</b>
                <p>{{ preview?.description || draft.description }}</p>
                <small>{{ domain }}</small>
              </div>
            </div>
            <p v-if="previewError" class="sm__err">{{ previewError }}</p>
          </div>
        </div>
      </section>

      <section class="nova-card sm__card">
        <header class="sm__head">
          <div>
            <h2>Đặt riêng từng chiến dịch</h2>
            <p class="sm__muted">Áp cho mọi link của chiến dịch (cả link mã và link id). Ô để trống thì theo mẫu. Có thể dùng biến như mẫu.</p>
          </div>
          <div class="sm__adds"><Combobox v-model="addCampaign" :options="addOptions" placeholder="+ Thêm chiến dịch…" /></div>
        </header>
        <p v-if="!owns.length" class="sm__muted">Chưa đặt riêng chiến dịch nào.</p>
        <div v-for="o in ownPager.rows" :key="o.campaign_id" class="sm__page">
          <button type="button" class="sm__img sm__img--sm" title="Đổi ảnh" :disabled="!!uploading" @click="pickImage(`c${o.campaign_id}`, (u) => (o.image_url = u))">
            <img v-if="o.image_url" :src="o.image_url" alt="" />
            <span><ImagePlus :size="14" /> Ảnh</span>
          </button>
          <div class="sm__fields">
            <div class="sm__name"><b>{{ byId.get(o.campaign_id)?.name || "Chiến dịch đã xoá" }}</b><small>{{ byId.get(o.campaign_id)?.slug }}</small></div>
            <label><span>Tiêu đề</span><input v-model="o.title" type="text" maxlength="200" placeholder="Để trống = theo mẫu" /></label>
            <label><span>Mô tả</span><input v-model="o.description" type="text" maxlength="500" placeholder="Để trống = theo mẫu" /></label>
          </div>
          <div class="sm__side">
            <button type="button" aria-label="Xem trước" title="Xem trước" @click="previewId = o.campaign_id"><Eye :size="15" /></button>
            <button v-if="o.image_url" type="button" aria-label="Bỏ ảnh" title="Bỏ ảnh" @click="o.image_url = ''"><X :size="15" /></button>
            <button type="button" aria-label="Xóa" title="Xóa" class="sm__del" @click="removeOwn(o)"><Trash2 :size="15" /></button>
          </div>
        </div>
        <ListPager :pager="ownPager" />
      </section>

      <section class="nova-card sm__card">
        <header class="sm__head">
          <div>
            <h2>Đặt riêng link khác</h2>
            <p class="sm__muted">Theo đường dẫn chính xác trong app (vd. /dang-ky). Thắng mọi cài đặt khác của link đó.</p>
          </div>
          <div class="sm__adds"><button type="button" class="sm__add" @click="addPage('/')"><Plus :size="15" /> Thêm link</button></div>
        </header>
        <p v-if="!draft.pages.length" class="sm__muted">Chưa đặt riêng link nào. Ô nào để trống thì dùng thông tin tự động / mặc định.</p>
        <div v-for="(p, i) in pagePager.rows" :key="i" class="sm__page">
          <button type="button" class="sm__img sm__img--sm" title="Đổi ảnh" :disabled="!!uploading" @click="pickImage(`p${i}`, (u) => (p.image_url = u))">
            <img v-if="p.image_url" :src="p.image_url" alt="" />
            <span><ImagePlus :size="14" /> Ảnh</span>
          </button>
          <div class="sm__fields sm__fields--2">
            <label><span>Link (đường dẫn trong app)</span><input v-model="p.path" type="text" spellcheck="false" placeholder="/dang-ky" /></label>
            <label><span>Tiêu đề</span><input v-model="p.title" type="text" maxlength="120" placeholder="Để trống = tự động" /></label>
            <label><span>Mô tả</span><input v-model="p.description" type="text" maxlength="300" placeholder="Để trống = tự động" /></label>
          </div>
          <div class="sm__side">
            <button v-if="p.image_url" type="button" aria-label="Bỏ ảnh" title="Bỏ ảnh" @click="p.image_url = ''"><X :size="15" /></button>
            <button type="button" aria-label="Xóa" title="Xóa" class="sm__del" @click="removePage(p)"><Trash2 :size="15" /></button>
          </div>
        </div>
        <ListPager :pager="pagePager" />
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
.sm__fields--2 { grid-template-columns: 1fr 1fr; }
.sm__fields--2 label:last-child { grid-column: 1 / -1; }
.sm__camp { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 18px; align-items: start; }
.sm__camp--off .sm__fields { opacity: .55; }
.sm__chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: -4px; }
.sm__chips button { padding: 3px 10px; border: 1px solid var(--hub-line, #d1d5db); border-radius: 999px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 8%, transparent); color: var(--hub-accent, #6d4aff); font: inherit; font-size: .78rem; font-weight: 600; cursor: pointer; }
.sm__chips button:disabled { cursor: default; opacity: .6; }
.sm__hint { margin: 0; font-size: .78rem; color: var(--hub-muted, #6b7280); }
.sm__hint code { font-size: .76rem; }
.sm__radio { display: flex; flex-wrap: wrap; gap: 6px 16px; align-items: center; font-size: .86rem; }
.sm__radio > span { font-size: .8rem; color: var(--hub-muted, #6b7280); }
.sm__fields .sm__radio label { display: inline-flex; gap: 6px; align-items: center; cursor: pointer; font-size: .86rem; color: var(--hub-text, inherit); }
.sm__fields .sm__radio input { flex: none; width: auto !important; min-width: 0 !important; min-height: 0 !important; padding: 0; margin: 0; }
.sm__pv { display: grid; gap: 10px; }
.sm__pvpick { display: grid; gap: 4px; font-size: .8rem; color: var(--hub-muted, #6b7280); }
.sm__zalo { overflow: hidden; border-radius: 10px; background: #fff; color: #081c36; box-shadow: 0 1px 3px rgba(0, 0, 0, .12); border: 1px solid #e3e6ea; }
.sm__zalo img, .sm__zalo-noimg { display: block; width: 100%; aspect-ratio: 1200 / 630; object-fit: cover; background: #eef0f3; }
.sm__zalo-text { display: grid; gap: 4px; padding: 10px 12px 12px; }
.sm__zalo-text b { font-size: .92rem; line-height: 1.3; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.sm__zalo-text p { margin: 0; font-size: .8rem; line-height: 1.35; color: #5a6981; display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.sm__zalo-text small { font-size: .74rem; color: #7589a3; }
.sm__err { margin: 0; font-size: .8rem; color: #dc2626; }
.sm__name { display: flex; gap: 8px; align-items: baseline; flex-wrap: wrap; }
.sm__name small { color: var(--hub-muted, #6b7280); font-size: .78rem; }
.sm__side { display: grid; gap: 6px; }
.sm__side button { display: grid; place-items: center; width: 32px; height: 32px; border: 1px solid var(--hub-line, #e5e7eb); border-radius: 10px; background: transparent; color: inherit; cursor: pointer; }
.sm__del { color: #dc2626 !important; }
@media (max-width: 900px) { .sm__row, .sm__camp { grid-template-columns: 1fr; } }
@media (max-width: 767px) { .sm { padding: 0 16px 16px; } .sm__top { justify-content: flex-end; } .sm__page { grid-template-columns: 1fr; } .sm__fields--2 { grid-template-columns: 1fr; } .sm__side { display: flex; } .sm__img--sm { width: 180px; } }
</style>
