<script setup lang="ts">
import { Bot, Check, ExternalLink, KeyRound, LoaderCircle, Save, ShieldCheck } from "lucide-vue-next"
import { useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Config = { enabled: boolean; configured: boolean; model: string; key_tail: string; fallback_configured: boolean; fallback_tail: string; knowledge: string; user_limit: number; day_limit: number; studio_connected?: boolean; management_url?: string }
const client = useQueryClient()
const ember = useEmberDock()
const form = reactive<Config>({ enabled: false, configured: false, model: "openai/gpt-oss-120b", key_tail: "", fallback_configured: false, fallback_tail: "", knowledge: "", user_limit: 0, day_limit: 0 })
const key = ref("")
const fallback = ref("")
const clearKey = ref(false)
const clearFallback = ref(false)
const loading = ref(true)
const saving = ref(false)
const error = ref("")
const saved = ref(false)
const { can, tenant } = useAccess()
const allowed = computed(() => can("settings.manage") && tenant.context?.scope === "TENANT")
async function load() {
  loading.value = true
  error.value = ""
  try { const res = await api<{ data: Config }>("/api/v1/tenant/ai/settings"); Object.assign(form, res.data) }
  catch (e) { error.value = e instanceof Error ? e.message : "Chưa tải được cấu hình AI." }
  finally { loading.value = false }
}
async function save() {
  saving.value = true
  error.value = ""
  saved.value = false
  try {
    const res = await api<{ data: Config }>("/api/v1/tenant/ai/settings", { method: "PUT", body: { enabled: form.enabled, model: form.model, knowledge: form.knowledge, user_limit: Number(form.user_limit), day_limit: Number(form.day_limit), api_key: key.value, fallback_api_key: fallback.value, clear_key: clearKey.value, clear_fallback_key: clearFallback.value } })
    Object.assign(form, res.data)
    key.value = ""
    fallback.value = ""
    clearKey.value = false
    clearFallback.value = false
    saved.value = true
    void client.invalidateQueries({ queryKey: ["ai-status"] })
  } catch (e) { error.value = e instanceof Error ? e.message : "Chưa lưu được cấu hình AI." }
  finally { saving.value = false }
}
function addKnowledgeTemplate(){
 const sample="\n\nTHUẬT NGỮ\nVP / VPBank / vê pê: cùng chỉ chiến dịch VPBank. Nếu nghe chưa rõ tên chiến dịch thì hỏi lại.\n\nCÂU HỎI THƯỜNG GẶP\nCâu hỏi: [Câu Publisher thường hỏi]\nTrả lời chuẩn: [Hướng dẫn đã xác nhận của đơn vị]\nNguồn / ngày cập nhật: [Tài liệu chính thức]\nKhi thiếu thông tin: hỏi lại chiến dịch, giai đoạn và vấn đề đang gặp.\n"
 if(form.knowledge.length+sample.length>10000){error.value="Phần kiến thức đã gần đầy. Bạn rút gọn trước khi chèn mẫu nhé.";return}
 form.knowledge+=sample;saved.value=false
}
onMounted(() => { if (allowed.value) void load(); else loading.value = false })
</script>
<template>
  <div class="aic">
    <header class="aic__head"><div><NuxtLink to="/setting">← Cài đặt</NuxtLink><h1>Trợ lý Ember</h1><p>Kiến thức chiến dịch, phân tích số liệu và hướng dẫn Publisher trong cùng một cuộc trò chuyện.</p></div><button type="button" class="aic__link" @click="ember.openChat()"><Bot :size="17" />Mở Ember</button></header>
    <p v-if="!allowed" role="alert">Chỉ quản trị viên có phạm vi toàn đơn vị được cấu hình AI.</p>
    <p v-else-if="loading" role="status">Đang tải cấu hình…</p>
    <form v-else class="aic__form" @submit.prevent="save">
      <section class="aic__card"><div class="aic__section"><span class="aic__badge"><Bot :size="23" /></span><div><h2>AI trong HUB</h2><p>Phục vụ Admin và Publisher theo phân quyền hiện tại.</p></div><label class="aic__toggle"><input v-model="form.enabled" type="checkbox" />Bật trợ lý</label></div><div class="aic__features"><span>Tư vấn offer & traffic</span><span>Phân tích dữ liệu thật</span><span>Hỗ trợ & chăm sóc khách</span><span>Trò chuyện thoại</span></div></section>
      <section v-if="form.studio_connected && form.management_url" class="aic__card"><h2>Quản lý mô hình trên VPS</h2><p>Ember đã kết nối Studio riêng. Mô hình, khóa API, tài liệu và job fine-tune được quản lý tại đó; dữ liệu báo cáo và phân quyền vẫn thuộc HUB.</p><a :href="form.management_url" target="_blank" rel="noopener noreferrer" class="aic__studio-link">Mở Ember Studio ↗</a></section>
      <template v-else>
      <section class="aic__card"><h2><KeyRound :size="19" />Kết nối miễn phí</h2><p>Dùng tài khoản Groq Free. Khi hết quota, chuyển sang OpenRouter nếu bạn đã nhập key dự phòng; chỉ dùng bộ định tuyến <code>openrouter/free</code>. Hết cả hai thì dừng. Không có model trả phí trong luồng dự phòng.</p>
        <div class="aic__grid"><div class="aic__field"><span>Ember tự điều phối</span><p>Ba AI luân phiên tiếp nhận câu hỏi. Khi một AI hết quota hoặc gặp lỗi, Ember chuyển sang AI còn lại và giữ lịch sử trò chuyện.</p><small>Người dùng chỉ cần hỏi, không chọn model. Nhận giọng nói bằng Whisper.</small></div><div class="aic__field"><label for="ai-groq-key">Groq API key</label><input id="ai-groq-key" v-model="key" type="password" autocomplete="new-password" :placeholder="form.configured ? `Đã lưu ····${form.key_tail} — để trống để giữ` : 'Nhập API key Groq'" /><span class="aic__key-options"><a href="https://console.groq.com/keys" target="_blank" rel="noopener noreferrer">Lấy key Groq <ExternalLink :size="12" /></a><label v-if="form.configured"><input v-model="clearKey" type="checkbox" />Gỡ key đã lưu</label></span></div></div>
        <div class="aic__field"><label for="ai-router-key">OpenRouter API key · dự phòng, không bắt buộc</label><input id="ai-router-key" v-model="fallback" type="password" autocomplete="new-password" :placeholder="form.fallback_configured ? `Đã lưu ····${form.fallback_tail} — để trống để giữ` : 'Nhập khi muốn dự phòng bằng model miễn phí'" /><span class="aic__key-options"><a href="https://openrouter.ai/settings/keys" target="_blank" rel="noopener noreferrer">Lấy key OpenRouter <ExternalLink :size="12" /></a><label v-if="form.fallback_configured"><input v-model="clearFallback" type="checkbox" />Gỡ key dự phòng</label></span></div>
        <p class="aic__hint"><ShieldCheck :size="17" />Key được mã hóa trên máy chủ. Lượt chat, kiến thức liên quan và số liệu trong phạm vi quyền người hỏi sẽ được gửi tới nhà cung cấp đã cấu hình. Ghi âm gửi tới Whisper để chuyển thành chữ. Khi chọn giọng trực tuyến, phần văn bản cần đọc được gửi tới Microsoft. Giọng dự phòng xử lý trên VPS riêng. Không lưu bản ghi âm hay lời đọc câu trả lời.</p>
      </section>
      <section class="aic__card"><h2>Không giới hạn lượt trong HUB</h2><p>HUB không chặn theo số câu hỏi, bản ghi âm hoặc hạn mức ngày. Quota bên Groq/OpenRouter vẫn theo tài khoản nhà cung cấp; khi hết quota, Ember thử AI còn lại.</p></section>
      <section class="aic__card" id="ember-knowledge"><h2>Kiến thức &amp; huấn luyện Ember</h2><p>Nhập thuật ngữ, câu hỏi thường gặp và câu trả lời chuẩn của đơn vị rồi bấm Lưu. Ember tra cứu phần này ở lượt hỏi tiếp theo. Trò chuyện thông thường không tự huấn luyện lại model. Chính sách và hoa hồng của từng chiến dịch vẫn lấy từ HUB.</p><button type="button" class="aic__template" @click="addKnowledgeTemplate">Chèn mẫu hướng dẫn &amp; hỏi đáp</button><textarea v-model="form.knowledge" rows="9" maxlength="10000" placeholder="Ví dụ: quy trình hỗ trợ khi chưa ghi nhận đơn, tiêu chuẩn traffic chất lượng của đơn vị, cách liên hệ AM…" aria-label="Kiến thức nghiệp vụ bổ sung" /><small>{{ form.knowledge.length.toLocaleString('vi-VN') }}/10.000 ký tự</small></section>
      </template>
      <section v-if="form.studio_connected" class="aic__card"><h2>Không giới hạn lượt trong HUB</h2><p>Không có hạn mức theo ngày cho câu hỏi hoặc nhận giọng. Quota của API bên ngoài và tài nguyên VPS vẫn quyết định khả năng xử lý.</p></section>
      <p v-if="error" class="aic__error" role="alert">{{ error }}</p><div class="aic__save"><span v-if="saved" role="status"><Check :size="17" />Đã lưu cấu hình</span><button type="submit" :disabled="saving"><LoaderCircle v-if="saving" class="aic__spin" :size="17" /><Save v-else :size="17" />{{ saving ? "Đang lưu…" : "Lưu cấu hình AI" }}</button></div>
    </form>
  </div>
</template>
<style scoped>
.aic { max-width:1100px; margin:0 auto; display:grid; gap:24px; color:var(--hub-text,#201c35); }.aic__head { display:flex; align-items:center; justify-content:space-between; gap:16px; }.aic__head a { color:var(--hub-muted,#777); text-decoration:none; font-size:13px; }.aic__head h1 { margin:10px 0 5px; font-size:27px; font-weight:650; }.aic__head p { margin:0; color:var(--hub-muted,#777); font-size:14px; }.aic__link { display:flex; align-items:center; gap:7px; white-space:nowrap; }.aic__form { display:grid; gap:18px; }.aic__card { padding:25px; border:1px solid var(--hub-line,#e7e2ef); border-radius:22px; background:var(--hub-card,#fff); display:grid; gap:16px; }.aic h2 { display:flex; gap:8px; align-items:center; margin:0; font-size:17px; font-weight:650; }.aic__card p { margin:0; color:var(--hub-muted,#777); font-size:13px; line-height:1.7; }.aic__section { display:flex; align-items:center; gap:13px; }.aic__section p { margin-top:3px; }.aic__badge { display:grid; place-items:center; width:46px; height:46px; color:var(--hub-accent,#7c5cff); border-radius:15px; background:color-mix(in srgb,var(--hub-accent,#7c5cff) 12%,transparent); }.aic__toggle { display:flex; align-items:center; gap:8px; margin-left:auto; white-space:nowrap; font-size:13px; }.aic__features { display:flex; flex-wrap:wrap; gap:8px; }.aic__features span { border:1px solid var(--hub-line,#e7e2ef); border-radius:999px; padding:6px 11px; font-size:12px; color:var(--hub-muted,#777); }.aic__grid { display:grid; grid-template-columns:1fr 1fr; gap:22px; }.aic__grid > label,.aic__field { display:grid; gap:9px; font-size:13px; align-content:start; }.aic input:not([type=checkbox]),.aic select,.aic textarea { width:100%; min-width:0; font:inherit; color:inherit; border:1px solid var(--hub-line,#e7e2ef); border-radius:12px; padding:11px 13px; background:var(--hub-card,#fff); }.aic textarea { font-size:14px; line-height:1.7; resize:vertical; }.aic small { color:var(--hub-muted,#777); font-size:11px; }.aic__key-options { display:flex; align-items:center; justify-content:space-between; gap:10px; font-size:11px; }.aic__key-options a { display:flex; align-items:center; gap:5px; color:var(--hub-accent,#7c5cff); text-decoration:none; }.aic__key-options label { display:flex; align-items:center; gap:5px; }.aic__hint { display:flex; align-items:flex-start; gap:9px; padding:13px; background:color-mix(in srgb,var(--hub-accent,#7c5cff) 5%,transparent); border-radius:12px; }.aic__hint svg { flex:none; margin-top:3px; }.aic__save { display:flex; justify-content:flex-end; align-items:center; gap:15px; }.aic__save span { display:flex; gap:6px; align-items:center; color:#32a47a; font-size:13px; }.aic__save button { display:flex; align-items:center; gap:8px; padding:12px 19px; border:0; border-radius:999px; background:var(--hub-accent,#7c5cff); color:white; font:inherit; font-size:14px; cursor:pointer; }.aic__save button:disabled { opacity:.5; }.aic__error { margin:0; color:#e05c67; font-size:13px; }.aic__spin { animation:aic-spin 1s linear infinite; }@keyframes aic-spin {to{transform:rotate(360deg)}}@media(max-width:700px) { .aic__head {align-items:flex-start}.aic__head h1 {font-size:22px}.aic__card {padding:18px}.aic__grid {grid-template-columns:1fr;gap:18px}.aic__section {flex-wrap:wrap}.aic__toggle {margin-left:0}.aic__key-options {flex-wrap:wrap} }
</style>

<style scoped>.aic__head button.aic__link{border:1px solid var(--hub-line,#ddd);padding:10px 14px;border-radius:12px;background:var(--hub-card,#fff);cursor:pointer;color:var(--hub-text,#222);font:inherit;font-size:13px}</style>

<style scoped>#ember-knowledge{scroll-margin-top:90px}.aic__template{justify-self:start;padding:9px 12px;border:1px solid var(--hub-line,#ddd);border-radius:10px;background:var(--hub-card,#fff);color:var(--hub-accent,#7c5cff);font:inherit;font-size:12px;cursor:pointer}</style>

<style scoped>.aic__studio-link{display:inline-flex;justify-self:start;background:var(--hub-accent,#7c5cff);color:white;text-decoration:none;padding:12px 17px;border-radius:12px;font-size:14px}</style>
