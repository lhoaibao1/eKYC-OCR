<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { AlertTriangle, CheckCircle2, PlugZap, Save } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Cài đặt → Rút tiền tự động (owner, 2026-10-11): payout gateways (chi hộ). A withdrawal is transferred to the member's
// bank account through the active gateway when the admin presses "Chuyển tự động" (or by itself, if switched on),
// and marked paid when the gateway says it succeeded. Only gateways wired to their real API can be switched on;
// the others keep their keys until their API documents arrive.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Gateway = { key: string; label: string; ready: boolean; note: string; fields: string[]; secret: string[]; values: Record<string, string | { set: boolean }> }
type Config = { active: string; auto_send: boolean; max_per_tx: number; max_per_day: number; gateways: Gateway[]; updated_at?: string; updated_by?: string }
const fieldLabel: Record<string, string> = {
  client_id: "Client ID", api_key: "API Key", checksum_key: "Checksum Key", partner_code: "Partner code", access_key: "Access key", secret_key: "Secret key",
  tmn_code: "Mã website (TMN code)", hash_secret: "Hash secret", app_id: "App ID", key1: "Key 1", key2: "Key 2", bank: "Ngân hàng", client_secret: "Client secret",
}
const client = useQueryClient()
const key = ["/api/v1/payout-gateway"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Config }>("/api/v1/payout-gateway") })
const form = reactive({ active: "", auto_send: false, max_per_tx: 0, max_per_day: 0 })
const values = ref<Record<string, Record<string, string>>>({})
watch(() => query.data.value?.data, (d) => {
  if (!d) return
  Object.assign(form, { active: d.active, auto_send: d.auto_send, max_per_tx: d.max_per_tx, max_per_day: d.max_per_day })
  values.value = Object.fromEntries(d.gateways.map((g) => [g.key, Object.fromEntries(g.fields.map((f) => [f, g.secret.includes(f) ? "" : String(g.values[f] ?? "")]))]))
}, { immediate: true })
const isSet = (g: Gateway, f: string) => typeof g.values[f] === "object" && (g.values[f] as { set: boolean }).set
const activeOptions = computed(() => [{ value: "", label: "Tắt — chuyển khoản tay" }, ...(query.data.value?.data.gateways ?? []).filter((g) => g.ready).map((g) => ({ value: g.key, label: g.label }))])
const saving = ref(false)
async function save() {
  if (form.active && !(await askConfirm({ kind: "money", title: "Bật rút tiền tự động: tiền thật sẽ được chuyển từ tài khoản chi hộ khi admin bấm Chuyển tự động. Tiếp tục?", ok: "Bật" }))) return
  saving.value = true
  try {
    client.setQueryData(key, await api<{ data: Config }>("/api/v1/payout-gateway", { method: "PUT", body: { ...form, values: values.value } }))
    toast({ tone: "success", title: "Đã lưu cài đặt rút tiền tự động" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
const testing = ref("")
async function test(g: Gateway) {
  testing.value = g.key
  try {
    const res = await api<{ data: { account: string } }>("/api/v1/payout-gateway/test", { method: "POST", body: { gateway: g.key } })
    toast({ tone: "success", title: `Kết nối được: ${res.data.account}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không kết nối được") })
  } finally {
    testing.value = ""
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Cài đặt" title="Rút tiền tự động" description="Chuyển tiền rút của thành viên qua cổng chi hộ vào tài khoản ngân hàng của họ. Tắt thì admin chuyển khoản tay như cũ." />
    <div class="pg-warn"><AlertTriangle :size="20" /><span>Đây là <b>tiền thật</b>. Nhập khoá lấy từ trang quản trị của cổng (đừng gửi qua chat). Bấm <b>Kiểm tra kết nối</b> chỉ đọc số dư tài khoản chi, không chuyển tiền.</span></div>
    <template v-if="query.data.value">
      <Card class="pg-card">
        <b class="pg-title">Chế độ</b>
        <div class="pg-grid">
          <Field label="Cổng đang dùng"><Select v-model="form.active" :options="activeOptions" /></Field>
          <Field label="Hạn mức mỗi lần (đ, 0 = không giới hạn)"><Input v-model.number="form.max_per_tx" type="number" min="0" step="1000" /></Field>
          <Field label="Hạn mức mỗi ngày (đ, 0 = không giới hạn)"><Input v-model.number="form.max_per_day" type="number" min="0" step="1000" /></Field>
        </div>
        <label class="pg-check"><input v-model="form.auto_send" type="checkbox" :disabled="!form.active" /> <span><b>Tự chuyển khi thành viên bấm rút</b> (trong hạn mức), không cần admin bấm. Mặc định tắt.</span></label>
        <small v-if="query.data.value.data.updated_by" class="pg-sub">Sửa lần cuối bởi {{ query.data.value.data.updated_by }}</small>
      </Card>
      <Card v-for="g in query.data.value.data.gateways" :key="g.key" class="pg-card">
        <div class="pg-head">
          <b class="pg-title">{{ g.label }}</b>
          <span class="pg-pill" :class="g.ready ? (form.active === g.key ? 'pg-pill--on' : 'pg-pill--ok') : 'pg-pill--off'">
            <CheckCircle2 v-if="g.ready && form.active === g.key" :size="14" /> {{ !g.ready ? "Chưa kết nối" : form.active === g.key ? "Đang dùng" : "Sẵn sàng" }}
          </span>
        </div>
        <p class="pg-note">{{ g.note }}</p>
        <div class="pg-grid">
          <Field v-for="f in g.fields" :key="f" :label="fieldLabel[f] || f">
            <Input v-model="values[g.key]![f]" :type="g.secret.includes(f) ? 'password' : 'text'" autocomplete="off" spellcheck="false" :placeholder="g.secret.includes(f) && isSet(g, f) ? 'Đã lưu — để trống nếu không đổi' : ''" />
          </Field>
        </div>
        <div v-if="g.ready" class="pg-foot"><Button type="button" variant="outline" :disabled="testing === g.key" @click="test(g)"><PlugZap :size="16" /> Kiểm tra kết nối</Button></div>
      </Card>
      <div class="pg-save"><Button type="button" :disabled="saving" @click="save"><Save :size="16" /> Lưu</Button></div>
    </template>
  </div>
</template>
<style scoped>
.pg-warn { display: flex; gap: 10px; align-items: flex-start; padding: 14px 16px; border-radius: 16px; background: #fff4df; color: #8a5200; font-size: .85rem; line-height: 1.5; }
.pg-warn :deep(svg) { flex-shrink: 0; }
.pg-card { padding: 16px 18px; display: grid; gap: 12px; }
.pg-head { display: flex; justify-content: space-between; align-items: center; gap: 10px; }
.pg-title { font-size: .98rem; }
.pg-note { margin: 0; font-size: .85rem; color: var(--hub-muted, #6b6880); }
.pg-sub { font-size: .78rem; color: var(--hub-muted, #6b6880); }
.pg-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
@media (max-width: 900px) { .pg-grid { grid-template-columns: 1fr; } }
.pg-check { display: flex; gap: 10px; align-items: flex-start; font-size: .88rem; line-height: 1.45; }
.pg-check input { width: 18px; height: 18px; margin-top: 1px; flex-shrink: 0; accent-color: #6d4aff; }
.pg-pill { display: inline-flex; align-items: center; gap: 4px; height: 24px; padding: 0 10px; border-radius: 999px; font-size: .75rem; font-weight: 700; white-space: nowrap; }
.pg-pill--on { background: #e6f6ef; color: #0f8a5f; }
.pg-pill--ok { background: #f0ecff; color: #6d4aff; }
.pg-pill--off { background: #f3f2f8; color: #6b6880; }
.pg-foot, .pg-save { display: flex; justify-content: flex-end; }
</style>
