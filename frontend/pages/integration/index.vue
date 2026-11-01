<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { Check, Copy, KeyRound, RefreshCw } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import "~/assets/integration.css"

// Tích hợp API → API key (owner, 2026-10-19: "Tạo api nhiệm vụ chỉ hiện api + pubid + api key để ngta lấy"): the API
// address, the Partner's Pub ID and its one API key, to copy. A new key replaces the old one at once.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const t = usePartnerTarget()
const ov = usePartnerIntegration()
const data = computed(() => ov.data.value?.data)
const issuing = ref(false)
async function issue() {
  if (data.value?.api_key && !(await askConfirm({ kind: "key", title: "Tạo API key mới? Key đang dùng sẽ ngừng hoạt động ngay, hệ thống đối tác phải đổi sang key mới." }))) return
  issuing.value = true
  try {
    await api(t.path("/api/v1/integration/key"), { method: "POST" })
    await client.invalidateQueries({ queryKey: ["/api/v1/integration"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/integration/partners"] })
    toast({ tone: "success", title: "Đã tạo API key" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tạo được API key") })
  } finally {
    issuing.value = false
  }
}
// The calls a partner makes (partner_api.go); /orders is the same as /conversions.
const endpoints = [
  { path: "/conversions", query: "?updated_from=2026-10-19&limit=100", desc: "Lấy đơn (conversion) có tạo mới hoặc đổi trạng thái trong khoảng thời gian; mặc định 24 giờ gần nhất, tối đa 31 ngày, 500 đơn / trang. Cùng dữ liệu: /orders." },
  { path: "/orders", query: "?status=approved&updated_from=2026-10-01&updated_to=2026-10-20", desc: "Giống /conversions. Lọc thêm status (pending, approved, rejected…) và campaign_code." },
  { path: "/campaigns", query: "", desc: "Các chiến dịch có link theo dõi, kèm link để gắn sub1…sub5." },
  { path: "/ping", query: "", desc: "Kiểm tra API key." },
]
const curlOf = (e: { path: string; query: string }) => `curl -H "Authorization: Token ${data.value?.api_key || "<API key>"}" "${data.value?.base_url ?? ""}${e.path}${e.query}"`
const copied = ref("")
async function copy(text: string, what: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = what
    setTimeout(() => (copied.value = ""), 1500)
  } catch {
    toast({ tone: "error", title: "Không sao chép được" })
  }
}
</script>
<template>
  <div class="itg">
    <PageHeader eyebrow="Tích hợp API" title="API key" :description="t.asAdmin.value ? 'Thông tin để đối tác gọi API lấy đơn: địa chỉ API, Pub ID và API key.' : 'Thông tin để hệ thống của bạn gọi API lấy đơn: địa chỉ API, Pub ID và API key.'" />
    <PartnerPicker />
    <p v-if="ov.isError.value" class="itg-note itg-note--bad">{{ errorMessage(ov.error.value, "Không tải được thông tin") }}</p>
    <p v-else-if="t.asAdmin.value && !t.partner.value" class="itg-note itg-note--info">Chọn đối tác ở trên, hoặc thêm đối tác ở trang <NuxtLink to="/integration/partners">Đối tác</NuxtLink>.</p>

    <section v-else-if="data" class="nova-card itg-card ak">
      <div class="ak-row">
        <span>Địa chỉ API</span>
        <code>{{ data.base_url }}</code>
        <button type="button" class="itg-btn" @click="copy(data.base_url, 'base')"><Check v-if="copied === 'base'" :size="14" /><Copy v-else :size="14" /> Sao chép</button>
      </div>
      <div class="ak-row">
        <span>Pub ID</span>
        <code>{{ data.pub_id || "—" }}</code>
        <button type="button" class="itg-btn" :disabled="!data.pub_id" @click="copy(data.pub_id, 'pub')"><Check v-if="copied === 'pub'" :size="14" /><Copy v-else :size="14" /> Sao chép</button>
      </div>
      <div class="ak-row">
        <span>API key</span>
        <template v-if="data.api_key">
          <code class="ak-key">{{ data.api_key }}</code>
          <div class="ak-btns">
            <button type="button" class="itg-btn" @click="copy(data.api_key, 'key')"><Check v-if="copied === 'key'" :size="14" /><Copy v-else :size="14" /> Sao chép</button>
          </div>
        </template>
        <template v-else>
          <span class="itg-muted">Chưa có API key.</span>
          <Button type="button" :disabled="issuing" @click="issue"><KeyRound :size="15" /> Tạo API key</Button>
        </template>
      </div>
      <div v-if="data.api_key" class="ak-foot">
        <small class="itg-muted">Tạo lúc {{ unixStamp(data.key_created_at ?? 0) }}{{ data.key_last_used_at ? ` · gọi API gần nhất ${unixStamp(data.key_last_used_at)}` : "" }}</small>
        <button type="button" class="itg-btn" :disabled="issuing" @click="issue"><RefreshCw :size="14" /> Tạo key mới</button>
      </div>
      <p class="itg-muted ak-how">Gửi key trong header <code>Authorization: Token &lt;API key&gt;</code>. Cách gọi và các trường dữ liệu: <NuxtLink :to="t.link('/integration/docs')">Tài liệu API</NuxtLink>.</p>
    </section>

    <section v-if="data && (!t.asAdmin.value || t.partner.value)" class="nova-card itg-card">
      <h2>Đường dẫn API</h2>
      <p class="itg-muted">Đầy đủ địa chỉ để gọi, kèm lệnh mẫu với API key ở trên.</p>
      <div class="ak-eps">
        <div v-for="e in endpoints" :key="e.path" class="ak-ep">
          <div class="ak-ep__head">
            <span class="ak-verb">GET</span>
            <code>{{ data.base_url }}{{ e.path }}</code>
            <button type="button" class="itg-btn" @click="copy(data.base_url + e.path, e.path)"><Check v-if="copied === e.path" :size="14" /><Copy v-else :size="14" /> Sao chép</button>
          </div>
          <p>{{ e.desc }}</p>
          <div class="ak-cmd">
            <code>{{ curlOf(e) }}</code>
            <button type="button" title="Sao chép lệnh" @click="copy(curlOf(e), 'cmd' + e.path)"><Check v-if="copied === 'cmd' + e.path" :size="14" /><Copy v-else :size="14" /></button>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
<style scoped>
.ak { display: grid; gap: 0; }
.ak-row { display: grid; grid-template-columns: 140px minmax(0, 1fr) auto; align-items: center; gap: 14px; padding: 14px 0; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
.ak-row:first-child { padding-top: 2px; }
.ak-row > span:first-child { font-size: .84rem; font-weight: 700; color: var(--hub-muted, var(--color-body-subtle)); }
.ak-row code { justify-self: start; max-width: 100%; padding: 6px 10px !important; font-size: .9rem !important; overflow-wrap: anywhere; }
.ak-key { letter-spacing: .02em; }
.ak-btns { display: flex; gap: 6px; }
.ak-foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; padding-top: 12px; }
.ak-how { margin-top: 12px !important; }
.ak-eps { display: grid; gap: 10px; margin-top: 10px; }
.ak-ep { display: grid; gap: 6px; padding: 12px 14px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.ak-ep__head { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.ak-ep__head code { flex: 1; min-width: 0; font-size: .86rem !important; overflow-wrap: anywhere; }
.ak-ep p { margin: 0; font-size: .84rem; color: var(--hub-muted, var(--color-body-subtle)); }
.ak-verb { padding: 2px 8px; border-radius: 6px; background: #16a34a; color: #fff; font-size: .72rem; font-weight: 800; }
.ak-cmd { display: flex; align-items: flex-start; gap: 8px; padding: 8px 10px; border-radius: 8px; background: #16142b; color: #e9e7ff; }
.ak-cmd code { flex: 1; min-width: 0; background: none !important; color: inherit; font-size: .78rem; overflow-wrap: anywhere; }
.ak-cmd button { flex-shrink: 0; display: grid; place-items: center; width: 28px; height: 28px; border: 0; border-radius: 7px; background: rgba(255, 255, 255, .12); color: inherit; cursor: pointer; }
@media (max-width: 767px) { .ak-row { grid-template-columns: 1fr; gap: 6px; } }
</style>
