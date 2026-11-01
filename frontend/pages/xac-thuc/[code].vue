<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { FileSearch, ShieldAlert, ShieldCheck } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"

// Public check of a document 3RDVN signed (backend doc_sign.go): the code printed on the document opens this page; it
// shows the kind of document, a masked title and when it was signed, and a file dropped here is compared with the one
// signed. Nothing personal is shown.
definePageMeta({ layout: "default" })
useHead({ title: "Xác thực chứng từ · 3RDVN", meta: [{ name: "robots", content: "noindex" }] })
type Doc = { code: string; label: string; title: string; sha256: string; signed_at: number; key_fp: string; valid: boolean }
const code = computed(() => String(useRoute().params.code ?? "").toUpperCase())
const q = useQuery({ queryKey: computed(() => ["/api/v1/verify", code.value]), queryFn: () => api<{ data: Doc }>(`/api/v1/verify/${encodeURIComponent(code.value)}`), retry: false })
const d = computed(() => q.data.value?.data)
const when = (n: number) => new Date(n * 1000).toLocaleString("vi-VN", { timeZone: "Asia/Ho_Chi_Minh", hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit", year: "numeric" })
const match = ref<boolean | null>(null)
const checking = ref(false)
async function pick(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ""
  if (!file) return
  const body = new FormData()
  body.append("file", file)
  checking.value = true
  try {
    match.value = (await api<{ data: { match: boolean } }>(`/api/v1/verify/${encodeURIComponent(code.value)}/file`, { method: "POST", body })).data.match
  } catch (err) {
    match.value = null
    alertText.value = errorMessage(err, "Không kiểm tra được file")
  } finally {
    checking.value = false
  }
}
const alertText = ref("")
</script>
<template>
  <main class="vf">
    <section class="vf-card">
      <p class="vf-brand">3RDVN · Xác thực chứng từ</p>
      <template v-if="q.isError.value">
        <ShieldAlert :size="44" class="vf-bad" />
        <h1>Không tìm thấy chứng từ</h1>
        <p>Không có chứng từ nào mang mã <code>{{ code }}</code>. Kiểm tra lại mã in trên chứng từ.</p>
      </template>
      <template v-else-if="d">
        <component :is="d.valid ? ShieldCheck : ShieldAlert" :size="44" :class="d.valid ? 'vf-ok' : 'vf-bad'" />
        <h1>{{ d.valid ? "Chứng từ do 3RDVN ký, còn nguyên vẹn" : "Chữ ký không hợp lệ" }}</h1>
        <dl>
          <dt>Mã xác thực</dt><dd><code>{{ d.code }}</code></dd>
          <dt>Loại</dt><dd>{{ d.label }}</dd>
          <dt>Chứng từ</dt><dd>{{ d.title }}</dd>
          <dt>Ký lúc</dt><dd>{{ when(d.signed_at) }}</dd>
          <dt>Khóa ký</dt><dd><code>{{ d.key_fp }}</code></dd>
        </dl>
        <label class="vf-drop">
          <FileSearch :size="20" />
          <span>Có file trong tay? Chọn file để kiểm tra có đúng là bản đã ký không.</span>
          <input type="file" :disabled="checking" @change="pick" />
        </label>
        <p v-if="match === true" class="vf-res vf-ok">✔ File trùng khớp với bản 3RDVN đã ký.</p>
        <p v-else-if="match === false" class="vf-res vf-bad">✘ File khác với bản đã ký (đã bị sửa hoặc không phải chứng từ này).</p>
        <p v-if="alertText" class="vf-res vf-bad">{{ alertText }}</p>
        <p class="vf-small">Chữ ký điện tử của 3RDVN (khóa {{ d.key_fp }}). Trang này không hiển thị thông tin cá nhân.</p>
      </template>
    </section>
  </main>
</template>
<style scoped>
.vf { min-height: 100dvh; display: grid; place-items: center; padding: 24px 16px; background: #f6f4fb; color: #1c1630; }
.vf-card { display: grid; justify-items: center; gap: 12px; width: min(520px, 100%); padding: 28px 24px; border-radius: 24px; background: #fff; box-shadow: 0 20px 50px -24px rgba(30, 20, 80, .35); text-align: center; }
.vf-brand { margin: 0; font-size: .78rem; font-weight: 800; letter-spacing: .08em; text-transform: uppercase; color: #6d4aff; }
.vf-card h1 { margin: 0; font-size: 1.25rem; font-weight: 800; color: #1c1630 !important; }
.vf-card p { margin: 0; font-size: .92rem; color: #4b4560; }
.vf-ok { color: #059669; }
.vf-bad { color: #dc2626; }
dl { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 8px 14px; width: 100%; margin: 6px 0 0; padding: 14px 16px; border-radius: 14px; background: #f6f4fb; text-align: left; font-size: .9rem; }
dt { color: #6b6580; }
dd { margin: 0; font-weight: 600; overflow-wrap: anywhere; }
.vf-drop { display: flex; align-items: center; gap: 10px; width: 100%; padding: 12px 14px; border-radius: 14px; border: 1px dashed #c9bff5; color: #4b4560; font-size: .86rem; text-align: left; cursor: pointer; }
.vf-drop input { display: none; }
.vf-res { font-weight: 700; }
.vf-small { font-size: .78rem !important; color: #8a849c !important; }
</style>
