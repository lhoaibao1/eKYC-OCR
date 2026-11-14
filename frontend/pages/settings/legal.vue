<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ExternalLink, RotateCcw, Save } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Kind = "privacy" | "terms"
type Page = { title: string; body: string; updated_at: string }
type Payload = { pages: Record<Kind, Page>; defaults: Record<Kind, Page> }
const { can } = useAccess()
const manage = computed(() => can("settings.manage"))
const client = useQueryClient()
const key = ["/api/v1/tenant/legal"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Payload }>("/api/v1/tenant/legal") })
const origin = import.meta.client ? window.location.origin : ""
const kinds: { key: Kind; label: string; path: string }[] = [
  { key: "privacy", label: "Bảo vệ dữ liệu cá nhân", path: "/privacy" },
  { key: "terms", label: "Điều khoản sử dụng", path: "/terms" },
]
const active = ref<Kind>("privacy")
const drafts = reactive<Record<Kind, Page>>({ privacy: { title: "", body: "", updated_at: "" }, terms: { title: "", body: "", updated_at: "" } })
const pristine = ref("")
watch(() => query.data.value?.data, (d) => {
  if (!d) return
  Object.assign(drafts.privacy, d.pages.privacy)
  Object.assign(drafts.terms, d.pages.terms)
  pristine.value = JSON.stringify(drafts)
}, { immediate: true })
const dirty = computed(() => pristine.value !== "" && JSON.stringify(drafts) !== pristine.value)
const draft = computed(() => drafts[active.value])
const saving = ref(false)
async function save() {
  saving.value = true
  try {
    const res = await api<{ data: Payload }>("/api/v1/tenant/legal", { method: "PUT", body: { pages: drafts } })
    client.setQueryData(key, res)
    toast({ tone: "success", title: "Đã lưu" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
function restore() {
  const def = query.data.value?.data.defaults[active.value]
  if (def) Object.assign(drafts[active.value], { title: def.title, body: def.body })
}
</script>
<template>
  <div class="lg-page">
    <PhoneHead title="Chính sách và điều khoản" />
    <div class="lg-top">
      <div>
        <NuxtLink to="/setting" class="lg-back">← Cài đặt</NuxtLink>
        <h1>Chính sách và điều khoản</h1>
        <p>Hai trang công khai, dùng để điền vào Google (Branding → Privacy policy / Terms of Service). Hãy đọc lại và sửa cho đúng với công ty.</p>
      </div>
      <Button type="button" :disabled="!manage || saving || !dirty" @click="save"><Save :size="15" /> {{ "Lưu" }}</Button>
    </div>
    <LoadingState v-if="query.isPending.value" />
    <section v-else class="nova-card lg-card">
      <div class="lg-tabs">
        <button v-for="k in kinds" :key="k.key" type="button" :aria-pressed="active === k.key" @click="active = k.key">{{ k.label }}</button>
      </div>
      <div class="lg-link">
        <span>Link công khai</span>
        <code>{{ origin }}{{ kinds.find((k) => k.key === active)!.path }}</code>
        <a :href="kinds.find((k) => k.key === active)!.path" target="_blank" rel="noopener">Mở trang <ExternalLink :size="13" /></a>
      </div>
      <Field label="Tiêu đề"><Input v-model="draft.title" maxlength="120" :disabled="!manage" /></Field>
      <Field label="Nội dung">
        <textarea v-model="draft.body" class="lg-area" rows="22" maxlength="30000" :disabled="!manage" />
      </Field>
      <p class="lg-hint">Dòng trống để tách đoạn. Dòng bắt đầu bằng <code>## </code> là tiêu đề mục, <code>- </code> là gạch đầu dòng. <code v-text="'{' + '{thuong_hieu}' + '}'" /> là tên thương hiệu, <code v-text="'{' + '{lien_he}' + '}'" /> là email Reply-To trong Cài đặt → Email.</p>
      <div class="lg-foot">
        <Button type="button" variant="ghost" :disabled="!manage" @click="restore"><RotateCcw :size="15" /> Bản mặc định</Button>
        <span v-if="draft.updated_at" class="lg-hint">Cập nhật lần cuối: {{ draft.updated_at }}</span>
      </div>
    </section>
  </div>
</template>
<style scoped>
.lg-page { display: grid; gap: 16px; }
.lg-top { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; }
.lg-top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.lg-top p { margin: 6px 0 0; max-width: 60rem; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.lg-back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.lg-card { display: grid; gap: 14px; }
.lg-tabs { display: inline-flex; justify-self: start; gap: 4px; padding: 4px; border-radius: 12px; background: color-mix(in srgb, currentColor 6%, transparent); }
.lg-tabs button { padding: 8px 16px; border: 0; border-radius: 9px; background: transparent; color: inherit; cursor: pointer; font: inherit; font-size: .9rem; }
.lg-tabs button[aria-pressed="true"] { background: var(--hub-card, var(--color-neutral-primary, #fff)); box-shadow: 0 1px 3px rgba(0, 0, 0, .12); font-weight: 600; }
.lg-link { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding: 10px 12px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent); font-size: .88rem; }
.lg-link span { color: var(--hub-muted, var(--color-body-subtle)); }
.lg-link a { display: inline-flex; align-items: center; gap: 4px; margin-left: auto; color: var(--hub-accent, var(--color-brand)); font-weight: 600; }
.lg-area { width: 100%; padding: 12px 14px; resize: vertical; font: inherit; font-size: .92rem; line-height: 1.6; color: inherit; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 12px; background: transparent; }
.lg-area:focus { outline: none; border-color: var(--hub-accent, var(--color-brand)); }
.lg-hint { margin: -6px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .8rem; }
.lg-hint code { padding: 0 4px; border-radius: 4px; background: color-mix(in srgb, currentColor 8%, transparent); }
.lg-foot { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding-top: 10px; border-top: 1px solid var(--hub-line, var(--color-border-default)); }
</style>
