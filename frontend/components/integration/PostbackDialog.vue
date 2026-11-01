<script setup lang="ts">
import { AlertTriangle, CheckCircle2, Circle, XCircle } from "lucide-vue-next"
import { mappedMacros, partnerMacroInfo } from "~/lib/partnerMacros"
import type { HookCampaign } from "~/composables/usePartnerIntegration"

// Tạo / sửa postback (Tích hợp API, owner 2026-10-19): pick the campaign, paste the partner's link, pick how HUB
// sends it — then every HUB macro is listed with whether the link carries it, so a missing order_id / status or a
// misspelt macro shows before saving. One postback = one campaign = one link.
export type PostbackDraft = { campaign: string; url: string; method: "GET" | "POST"; status: "active" | "disabled" }
const open = defineModel<boolean>("open", { default: false })
const props = defineProps<{ initial?: PostbackDraft | null; campaigns: HookCampaign[]; taken: string[]; saving?: boolean }>()
const emit = defineEmits<{ save: [draft: PostbackDraft] }>()
const draft = reactive<PostbackDraft>({ campaign: "", url: "", method: "GET", status: "active" })
watch(open, (v) => {
  if (v) Object.assign(draft, props.initial ?? { campaign: "", url: "", method: "GET", status: "active" })
})
const editing = computed(() => Boolean(props.initial))
const campaignOptions = computed(() => props.campaigns
  .filter((c) => c.id === props.initial?.campaign || !props.taken.includes(c.id))
  .map((c) => ({ value: c.id, label: `${c.name} · ${c.code}${c.status !== "active" ? " (đang tắt)" : ""}` })))
const check = computed(() => mappedMacros(draft.url))
const linkOk = computed(() => /^https?:\/\/[^\s/?#]+/.test(draft.url.trim()))
const missing = computed(() => (draft.method === "POST" ? [] : partnerMacroInfo.filter((m) => m.need && !check.value.found.has(m.key))))
const usedCount = computed(() => (draft.method === "POST" ? partnerMacroInfo.length : check.value.found.size))
const ready = computed(() => draft.campaign && linkOk.value && !missing.value.length && !check.value.unknown.length)
const braced = (m: string) => "{" + m + "}"
function insert(key: string) {
  const u = draft.url.trim()
  draft.url = /=$/.test(u) ? `${u}{${key}}` : `${u}${u.includes("?") ? "&" : "?"}${key}={${key}}`
}
// What HUB would call for a sample order.
const sample: Record<string, string> = {
  event: "new", conversion_id: "6f1c2b7e-1d0a-4f5e-9b8a-2c3d4e5f6a7b", order_id: "ORD123456", status: "approved", sale_amount: "20000000", commission: "180000",
  campaign_id: "0b9d3e12-7c4a-4f0e-a1d2-9e8f7a6b5c4d", campaign_code: "CAMP01", campaign_name: "Chiến dịch A", click_id: "clk_8f2c1a7d9e", sub1: "abc-789",
  sub2: "", sub3: "", sub4: "", sub5: "", member_code: "RD260130", created_at: "2026-10-19T03:05:11Z", updated_at: "2026-10-19T08:41:02Z",
}
const preview = computed(() => draft.url.replace(/\{([a-z0-9_]+)\}/g, (all, k: string) => (k in sample ? encodeURIComponent(sample[k]!) : all)))
function state(key: string, need?: boolean, advise?: boolean) {
  if (draft.method === "POST") return { tone: "ok", text: "Gửi trong body JSON" }
  if (check.value.found.has(key)) {
    const p = check.value.found.get(key)
    return { tone: "ok", text: p ? `Map vào tham số ${p}` : "Có trong đường dẫn" }
  }
  if (need) return { tone: "bad", text: "Thiếu — bắt buộc" }
  if (advise) return { tone: "warn", text: "Chưa map — nên có" }
  return { tone: "idle", text: "Không dùng" }
}
</script>
<template>
  <FormDialog v-model:open="open" :title="editing ? 'Sửa postback' : 'Tạo postback'" description="Một postback là một link nhận đơn cho một chiến dịch. HUB gọi link khi đơn của chiến dịch về và mỗi lần đơn đổi trạng thái." size="lg">
    <form class="pbd" @submit.prevent="ready && emit('save', { ...draft, url: draft.url.trim() })">
      <Field label="1. Chiến dịch">
        <Combobox v-model="draft.campaign" :options="campaignOptions" placeholder="Chọn chiến dịch" />
      </Field>
      <p v-if="!campaignOptions.length" class="pbd-warn">Mọi chiến dịch đều đã có postback. Sửa postback có sẵn thay vì tạo thêm.</p>

      <Field label="2. Link postback">
        <Textarea v-model="draft.url" rows="3" placeholder="https://api.doi-tac.vn/postback?order={order_id}&status={status}&click={sub1}&amount={sale_amount}" />
      </Field>
      <p v-if="draft.url.trim() && !linkOk" class="pbd-warn">Link phải bắt đầu bằng http:// hoặc https://</p>

      <div class="pbd-method">
        <span>3. Kiểu gửi</span>
        <label :class="{ on: draft.method === 'GET' }"><input v-model="draft.method" type="radio" value="GET" /> <b>GET</b><small>HUB thay macro trên link rồi gọi</small></label>
        <label :class="{ on: draft.method === 'POST' }"><input v-model="draft.method" type="radio" value="POST" /> <b>POST</b><small>HUB gửi body JSON gồm mọi trường tới link</small></label>
      </div>

      <section class="pbd-macros">
        <header>
          <b>Macro</b>
          <span v-if="missing.length" class="pbd-sum pbd-sum--bad"><XCircle :size="14" /> Thiếu {{ missing.map((m) => m.key).join(", ") }}</span>
          <span v-else-if="check.unknown.length" class="pbd-sum pbd-sum--bad"><XCircle :size="14" /> Có macro sai tên</span>
          <span v-else-if="draft.url.trim()" class="pbd-sum pbd-sum--ok"><CheckCircle2 :size="14" /> Đủ trường bắt buộc · {{ usedCount }}/{{ partnerMacroInfo.length }} macro</span>
        </header>
        <p v-if="check.unknown.length" class="pbd-warn"><AlertTriangle :size="14" /> HUB không có macro: <code v-for="u in check.unknown" :key="u">{{ braced(u) }}</code> — sửa đúng tên ở bảng dưới, không thì HUB gửi nguyên chữ.</p>
        <table>
          <thead><tr><th>Macro</th><th>Ý nghĩa</th><th>Trong link</th></tr></thead>
          <tbody>
            <tr v-for="m in partnerMacroInfo" :key="m.key" :class="`is-${state(m.key, m.need, m.advise).tone}`">
              <td><button type="button" :disabled="draft.method === 'POST'" :title="draft.method === 'POST' ? '' : 'Bấm để thêm vào link'" @click="insert(m.key)"><code>{{ braced(m.key) }}</code></button><small v-if="m.need" class="pbd-need">bắt buộc</small></td>
              <td>{{ m.label }}</td>
              <td class="pbd-state">
                <CheckCircle2 v-if="state(m.key).tone === 'ok'" :size="14" />
                <XCircle v-else-if="state(m.key, m.need).tone === 'bad'" :size="14" />
                <AlertTriangle v-else-if="state(m.key, m.need, m.advise).tone === 'warn'" :size="14" />
                <Circle v-else :size="14" />
                {{ state(m.key, m.need, m.advise).text }}
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="draft.method === 'GET' && linkOk" class="pbd-preview">
          <small>Ví dụ HUB sẽ gọi</small>
          <code>{{ preview }}</code>
        </div>
      </section>

      <label v-if="editing" class="pbd-pause"><input v-model="draft.status" type="checkbox" true-value="disabled" false-value="active" /> Tạm dừng postback này (bật lại thì gửi từ lúc bật, không gửi bù)</label>
      <div class="pbd-foot"><Button type="submit" :disabled="saving || !ready">{{ editing ? "Lưu" : "Tạo postback" }}</Button></div>
    </form>
  </FormDialog>
</template>
<style scoped>
.pbd { display: grid; gap: 14px; }
.pbd-warn { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin: -6px 0 0; font-size: .82rem; color: #dc2626; }
.pbd-method { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.pbd-method > span { grid-column: 1 / -1; font-size: .8rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.pbd-method label { display: grid; grid-template-columns: auto 1fr; align-items: center; column-gap: 8px; padding: 10px 12px; border-radius: 10px; border: 1px solid var(--hub-line, var(--color-border-default)); cursor: pointer; }
.pbd-method label.on { border-color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 7%, transparent); }
.pbd-method small { grid-column: 2; font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pbd-macros { display: grid; gap: 8px; padding: 12px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.pbd-macros header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; }
.pbd-sum { display: inline-flex; align-items: center; gap: 5px; font-size: .8rem; font-weight: 700; }
.pbd-sum--ok { color: #16a34a; }
.pbd-sum--bad { color: #dc2626; }
.pbd-macros table { width: 100%; border-collapse: collapse; font-size: .82rem; }
.pbd-macros th { padding: 6px 8px; text-align: left; font-size: .72rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
.pbd-macros td { padding: 5px 8px; border-top: 1px solid color-mix(in srgb, currentColor 6%, transparent); vertical-align: middle; }
.pbd-macros td:first-child { white-space: nowrap; }
.pbd-macros td button { padding: 0; border: 0; background: none; cursor: pointer; }
.pbd-macros td button:disabled { cursor: default; }
.pbd-macros td code { font-size: .78rem; padding: 1px 6px; border-radius: 5px; background: color-mix(in srgb, currentColor 7%, transparent); }
.pbd-need { margin-left: 6px; font-size: .68rem; font-weight: 700; color: #dc2626; }
.pbd-state { display: flex; align-items: center; gap: 5px; white-space: nowrap; font-weight: 600; }
.is-ok .pbd-state { color: #16a34a; }
.is-bad .pbd-state { color: #dc2626; }
.is-warn .pbd-state { color: #d97706; }
.is-idle .pbd-state { color: var(--hub-muted, #9ca3af); font-weight: 500; }
.pbd-preview { display: grid; gap: 3px; padding: 8px 10px; border-radius: 8px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent); }
.pbd-preview small { font-size: .72rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pbd-preview code { font-size: .76rem; overflow-wrap: anywhere; background: none; }
.pbd-pause { display: flex; align-items: center; gap: 8px; font-size: .88rem; }
.pbd-foot { display: flex; justify-content: flex-end; }
@media (max-width: 767px) { .pbd-method { grid-template-columns: 1fr; } .pbd-macros td:nth-child(2) { display: none; } }
</style>
