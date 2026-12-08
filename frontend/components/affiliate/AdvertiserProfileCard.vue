<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { normalizeImage } from "~/lib/image/normalize"
import { Building2, ImagePlus, KeyRound, Plus, Save, Trash2, UserRound, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// The partner's details (company, address, their AM and contacts, logo) and the API key used to connect to them.
// The key is write-only: once saved only its last four characters are shown.
const props = defineProps<{ id: string }>()
// The partner's AMs (owner, 2026-10-22: usually 2–3 people): a list, the first one also fills the old am_* fields.
type AM = { name: string; role: string; phone: string; email: string; zalo: string }
const blankAM = (): AM => ({ name: "", role: "", phone: "", email: "", zalo: "" })
type Profile = {
  company_name: string; tax_code: string; address: string; website: string
  am_name: string; am_phone: string; am_email: string; am_zalo: string; ams?: AM[]
  logo_url: string; api_url: string; api_pub_id: string; api_auth: string; has_api_key: boolean; api_key_tail: string; note: string
}
const { can } = useAccess()
const { locked } = useAdminCatalog()
const manage = computed(() => can("advertisers.manage") && !locked.value)
const client = useQueryClient()
const key = computed(() => ["/api/v1/advertisers", props.id, "profile"])
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Profile }>(`/api/v1/advertisers/${props.id}/profile`) })
const form = reactive({ company_name: "", tax_code: "", address: "", website: "", am_name: "", am_phone: "", am_email: "", am_zalo: "", api_url: "", api_pub_id: "", api_auth: "", note: "", ams: [blankAM()] as AM[] })
const authModes = [
  { value: "", label: "Chưa chọn" },
  { value: "query:token", label: "Trên đường dẫn (?token=…)" },
  { value: "query:token_private", label: "Trên đường dẫn (?token_private=…) · Ecomobi" },
  { value: "query:api-key", label: "Trên đường dẫn (?api-key=…), Scaleo / Dinos" },
  { value: "header:x-api-key", label: "Header x-api-key" },
  { value: "header:authorization-token", label: "Header Authorization: Token …" },
  { value: "header:authorization-bearer", label: "Header Authorization: Bearer …" },
  { value: "unknown", label: "Chưa rõ — chờ tài liệu đối tác" },
]
const apiKey = ref("")
watch(() => query.data.value?.data, (p) => { if (p) Object.assign(form, { ...p, ams: p.ams?.length ? p.ams.map((a) => ({ ...blankAM(), ...a })) : [blankAM()] }) }, { immediate: true })
const p = computed(() => query.data.value?.data)

const busy = ref(false)
async function save(extra: Record<string, unknown> = {}) {
  busy.value = true
  try {
    const res = await api<{ data: Profile }>(`/api/v1/advertisers/${props.id}/profile`, { method: "PUT", body: { ...form, ...(apiKey.value ? { api_key: apiKey.value } : {}), ...extra } })
    client.setQueryData(key.value, res)
    apiKey.value = ""
    await client.invalidateQueries({ queryKey: ["/api/v1/advertisers"] })
    toast({ tone: "success", title: "Đã lưu thông tin Advertiser" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
async function clearKey() {
  if ((await askConfirm({ kind: "delete", title: "Gỡ API key của Advertiser này? Kết nối sẽ ngừng.", ok: "Gỡ key" }))) save({ clear_api_key: true })
}
async function uploadLogo(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ""
  if (!file) return
  busy.value = true
  try {
    const body = new FormData()
    body.set("file", await normalizeImage(file))
    const res = await fetch(`/api/v1/advertisers/${props.id}/logo`, { method: "POST", credentials: "include", body })
    const payload = await res.json().catch(() => ({}))
    if (!res.ok) throw new Error(payload?.error?.message || "Không tải được logo")
    client.setQueryData(key.value, payload)
    await client.invalidateQueries({ queryKey: ["/api/v1/advertisers"] })
    toast({ tone: "success", title: "Đã cập nhật logo" })
  } catch (err) {
    toast({ tone: "error", title: err instanceof Error ? err.message : "Không tải được logo" })
  } finally {
    busy.value = false
  }
}
async function removeLogo() {
  client.setQueryData(key.value, await api<{ data: Profile }>(`/api/v1/advertisers/${props.id}/logo`, { method: "DELETE" }))
  await client.invalidateQueries({ queryKey: ["/api/v1/advertisers"] })
}
</script>
<template>
  <div class="adv">
    <section class="nova-card adv__card">
      <h3><Building2 :size="17" /> Công ty</h3>
      <div class="adv__logo">
        <span class="adv__logo-box"><img v-if="p?.logo_url" :src="p.logo_url" alt="" /><Building2 v-else :size="28" /></span>
        <div v-if="manage" class="adv__logo-acts">
          <label class="adv__btn"><ImagePlus :size="15" /> {{ p?.logo_url ? "Đổi logo" : "Tải logo" }}<input type="file" accept="image/*,.heic,.heif" hidden :disabled="busy" @change="uploadLogo" /></label>
          <button v-if="p?.logo_url" type="button" class="adv__btn adv__btn--ghost" :disabled="busy" @click="removeLogo">Gỡ</button>
          <small>PNG/JPG tối đa 5 MB · nền trơn được tự xóa</small>
        </div>
      </div>
      <div class="adv__grid">
        <Field label="Tên công ty"><Input v-model="form.company_name" placeholder="Công ty TNHH …" :disabled="!manage" /></Field>
        <Field label="Mã số thuế"><Input v-model="form.tax_code" :disabled="!manage" /></Field>
        <Field label="Địa chỉ" class="adv__span"><Input v-model="form.address" :disabled="!manage" /></Field>
        <Field label="Website" class="adv__span"><Input v-model="form.website" placeholder="https://…" :disabled="!manage" /></Field>
      </div>
    </section>

    <section class="nova-card adv__card">
      <h3><UserRound :size="17" /> AM phụ trách (phía Advertiser)</h3>
      <div v-for="(a, i) in form.ams" :key="i" class="adv__am">
        <div class="adv__am-head"><b>AM {{ i + 1 }}</b><button v-if="manage && form.ams.length > 1" type="button" class="adv__am-x" :aria-label="`Bỏ AM ${i + 1}`" @click="form.ams.splice(i, 1)"><X :size="15" /> Bỏ</button></div>
        <div class="adv__grid">
          <Field label="Họ tên"><Input v-model="a.name" :disabled="!manage" /></Field>
          <Field label="Phụ trách"><Input v-model="a.role" placeholder="VD: AM chính, đối soát, kỹ thuật" :disabled="!manage" /></Field>
          <Field label="Số điện thoại"><Input v-model="a.phone" inputmode="tel" :disabled="!manage" /></Field>
          <Field label="Email"><Input v-model="a.email" type="email" :disabled="!manage" /></Field>
          <Field label="Zalo / Telegram"><Input v-model="a.zalo" :disabled="!manage" /></Field>
        </div>
      </div>
      <button v-if="manage && form.ams.length < 10" type="button" class="adv__am-add" @click="form.ams.push(blankAM())"><Plus :size="15" /> Thêm AM</button>
      <Field label="Ghi chú"><Textarea v-model="form.note" rows="2" :disabled="!manage" /></Field>
    </section>

    <section v-if="manage" class="nova-card adv__card">
      <h3><KeyRound :size="17" /> Kết nối API</h3>
      <div class="adv__grid">
        <Field label="Địa chỉ API (nếu đối tác có)" class="adv__span"><Input v-model="form.api_url" placeholder="https://api.doitac.vn/…" spellcheck="false" /></Field>
        <Field label="Pub ID / mã tài khoản (nếu có)"><Input v-model="form.api_pub_id" spellcheck="false" /></Field>
        <Field label="Cách gửi API key"><Select v-model="form.api_auth" :options="authModes" placeholder="" /></Field>
        <Field label="API key" class="adv__span">
          <Input v-model="apiKey" type="password" autocomplete="new-password" :placeholder="p?.has_api_key ? `Đã lưu (…${p.api_key_tail}). Để trống nếu giữ nguyên` : 'Dán API key đối tác cấp'" />
        </Field>
      </div>
      <p class="adv__hint">API key được mã hóa khi lưu và không hiện lại. Có key, trạng thái kết nối của Advertiser chuyển sang “Đã cấu hình”.</p>
      <button v-if="p?.has_api_key" type="button" class="adv__btn adv__btn--danger" :disabled="busy" @click="clearKey"><Trash2 :size="14" /> Gỡ API key</button>
    </section>

    <div v-if="manage"><Button type="button" :disabled="busy" @click="save()"><Save :size="15" /> {{ "Lưu thông tin" }}</Button></div>
  </div>
</template>
<style scoped>
.adv { display: grid; gap: 14px; }
.adv__card { display: grid; gap: 12px; }
.adv__am { display: grid; gap: 8px; padding: 12px; border-radius: 14px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.adv__am-head { display: flex; align-items: center; justify-content: space-between; font-size: .86rem; }
.adv__am-x { display: inline-flex; align-items: center; gap: 4px; padding: 4px 8px; border: 0; border-radius: 8px; background: transparent; color: #dc2626; font: inherit; font-size: .82rem; cursor: pointer; }
.adv__am-add { justify-self: start; display: inline-flex; align-items: center; gap: 6px; height: 34px; padding: 0 12px; border-radius: 9px; border: 1px dashed var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .86rem; font-weight: 600; cursor: pointer; }
.adv__am-add:hover { border-color: var(--hub-accent, #6d4aff); color: var(--hub-accent, #6d4aff); }
.adv__card h3 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 1rem; font-weight: 600; color: inherit; }
.adv :deep(svg) { display: inline-block !important; }
.adv__grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.adv__span { grid-column: 1 / -1; }
.adv__logo { display: flex; align-items: center; gap: 16px; flex-wrap: wrap; }
.adv__logo-box { display: grid; place-items: center; width: 96px; height: 96px; padding: 8px; border: 1px dashed var(--color-border-default); border-radius: 14px; color: var(--hub-muted, #9ca3af); }
.adv__logo-box img { max-width: 100%; max-height: 100%; object-fit: contain; }
.adv__logo-acts { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.adv__logo-acts small { width: 100%; color: var(--hub-muted, var(--color-body-subtle)); font-size: .78rem; }
.adv__btn { display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .85rem; cursor: pointer; }
.adv__btn--ghost { border-style: dashed; }
.adv__btn--danger { justify-self: start; color: #dc2626; border-color: rgba(220, 38, 38, .35); }
.adv__hint { margin: 0; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
@media (max-width: 640px) { .adv__grid { grid-template-columns: minmax(0, 1fr); } }
</style>
