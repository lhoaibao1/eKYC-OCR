<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { History, Pause, Pencil, Play, Plus, Send, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import type { PostbackDraft } from "~/components/integration/PostbackDialog.vue"
import "~/assets/integration.css"

// Tích hợp API → Postback (owner, 2026-10-19): the list of postbacks — one link per campaign — that HUB calls with
// the order and its status, so the partner never has to poll. "Tạo postback" opens the dialog (campaign, link, GET /
// POST, macro check). Edit, test, history, pause and delete from the list. No API connection needed.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Hook = { id: string; name: string; url: string; method: "GET" | "POST"; campaigns: string[]; status: "active" | "disabled"; created_at: number; sent_24h: number; failed_24h: number; last_sent_at: number }
type Delivery = { id: number; order_id: string; status: string; event: string; url: string; attempts: number; http_status: number; response: string; error: string; next_at: number; sent_at: number; created_at: number }
const client = useQueryClient()
const t = usePartnerTarget()
const ov = usePartnerIntegration()
const campaigns = computed(() => ov.data.value?.data.campaigns ?? [])
const list = useQuery({ queryKey: computed(() => ["/api/v1/integration/postbacks", t.partner.value]), queryFn: () => api<{ data: Hook[] }>(t.path("/api/v1/integration/postbacks")), enabled: t.ready })
const hooks = computed(() => list.data.value?.data ?? [])
const campaignOf = (h: Hook) => campaigns.value.find((c) => c.id === h.campaigns[0])
const taken = computed(() => hooks.value.flatMap((h) => h.campaigns))
const refresh = async () => {
  await client.invalidateQueries({ queryKey: ["/api/v1/integration/postbacks"] })
  await client.invalidateQueries({ queryKey: ["/api/v1/integration/partners"] })
}

const dialog = ref(false)
const editing = ref<Hook | null>(null)
const initial = computed<PostbackDraft | null>(() => (editing.value ? { campaign: editing.value.campaigns[0] ?? "", url: editing.value.url, method: editing.value.method, status: editing.value.status } : null))
function openCreate() {
  editing.value = null
  dialog.value = true
}
function openEdit(h: Hook) {
  editing.value = h
  dialog.value = true
}
const saving = ref(false)
async function save(d: PostbackDraft) {
  saving.value = true
  const body = { campaigns: [d.campaign], url: d.url, method: d.method, status: d.status, events: ["new", "status"] }
  try {
    if (editing.value) await api(t.path(`/api/v1/integration/postbacks/${editing.value.id}`), { method: "PUT", body })
    else await api(t.path("/api/v1/integration/postbacks"), { method: "POST", body })
    dialog.value = false
    await refresh()
    toast({ tone: "success", title: editing.value ? "Đã lưu postback" : "Đã tạo postback — bấm Gửi thử để kiểm tra" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được postback") })
  } finally {
    saving.value = false
  }
}
async function setStatus(h: Hook, status: "active" | "disabled") {
  try {
    await api(t.path(`/api/v1/integration/postbacks/${h.id}`), { method: "PUT", body: { campaigns: h.campaigns, url: h.url, method: h.method, status, events: ["new", "status"] } })
    await refresh()
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đổi được") })
  }
}
async function remove(h: Hook) {
  if (!(await askConfirm({ kind: "delete", title: `Xóa postback của ${campaignOf(h)?.name ?? h.name}? HUB ngừng gửi tới link này.` }))) return
  try {
    await api(t.path(`/api/v1/integration/postbacks/${h.id}`), { method: "DELETE" })
    await refresh()
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  }
}

type TestResult = { url: string; method: string; http_status: number; response: string; ok: boolean; error?: string; body?: string }
const test = ref<{ hook: Hook; res: TestResult } | null>(null)
const testing = ref("")
async function sendTest(h: Hook) {
  testing.value = h.id
  try {
    test.value = { hook: h, res: (await api<{ data: TestResult }>(t.path(`/api/v1/integration/postbacks/${h.id}/test`), { method: "POST" })).data }
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gửi được") })
  } finally {
    testing.value = ""
  }
}

const historyOf = ref<Hook | null>(null)
const history = useQuery({
  queryKey: computed(() => ["/api/v1/integration/postbacks", historyOf.value?.id, "deliveries", t.partner.value]),
  queryFn: () => api<{ data: Delivery[] }>(t.path(`/api/v1/integration/postbacks/${historyOf.value!.id}/deliveries`)),
  enabled: computed(() => Boolean(historyOf.value)),
})
const statusLabel: Record<string, string> = { pending: "Chờ duyệt", approved: "Đã duyệt", rejected: "Từ chối", hold: "Tạm giữ", cancelled: "Hủy", paid: "Đã thanh toán" }
const historyRows = computed(() => history.data.value?.data ?? [])
const historyPager = usePager(historyRows)
</script>
<template>
  <div class="itg">
    <div class="pb-top">
      <PageHeader eyebrow="Tích hợp API" title="Postback" :description="t.asAdmin.value ? 'Link của đối tác mà HUB gọi khi đơn về và khi đơn đổi trạng thái — mỗi chiến dịch một link, để đối tác không phải gọi API liên tục.' : 'Link của bạn mà HUB gọi khi đơn về và khi đơn đổi trạng thái — mỗi chiến dịch một link, để bạn không phải gọi API liên tục.'" />
      <Button type="button" :disabled="!t.ready.value" @click="openCreate"><Plus :size="15" /> Tạo postback</Button>
    </div>
    <PartnerPicker />
    <p v-if="t.asAdmin.value && !t.partner.value" class="itg-note itg-note--info">Chọn đối tác ở trên, hoặc thêm đối tác ở trang <NuxtLink to="/integration/partners">Đối tác</NuxtLink>.</p>

    <section v-else-if="list.data.value" class="nova-card itg-card">
      <div v-if="!hooks.length" class="pb-empty">
        <b>Chưa có postback</b>
        <span>Tạo postback cho từng chiến dịch: chọn chiến dịch, dán link nhận, chọn kiểu gửi.</span>
        <Button type="button" @click="openCreate"><Plus :size="15" /> Tạo postback</Button>
      </div>
      <div v-else class="itg-table-wrap">
        <table class="itg-table">
          <thead><tr><th>Chiến dịch</th><th>Link postback</th><th>Kiểu</th><th>Trạng thái</th><th>24 giờ qua</th><th /></tr></thead>
          <tbody>
            <tr v-for="h in hooks" :key="h.id" :class="{ 'pb-off': h.status !== 'active' }">
              <td><b>{{ campaignOf(h)?.name ?? h.name }}</b><small><code>{{ campaignOf(h)?.code ?? "—" }}</code></small></td>
              <td><code class="pb-url" :title="h.url">{{ h.url }}</code></td>
              <td><span class="itg-chip">{{ h.method }}</span></td>
              <td><span class="itg-badge" :class="h.status !== 'active' ? 'itg-badge--idle' : h.failed_24h ? 'itg-badge--warn' : 'itg-badge--ok'"><i />{{ h.status !== "active" ? "Tạm dừng" : h.failed_24h ? "Có lỗi" : "Đang chạy" }}</span></td>
              <td>{{ h.sent_24h }} đã gửi<small v-if="h.failed_24h" class="pb-bad">{{ h.failed_24h }} lỗi</small><small v-else-if="h.last_sent_at">lần cuối {{ unixStamp(h.last_sent_at) }}</small></td>
              <td>
                <div class="itg-actions pb-actions">
                  <button type="button" class="itg-btn" :disabled="testing === h.id" @click="sendTest(h)"><Send :size="14" /> Gửi thử</button>
                  <button type="button" class="itg-btn" title="Lịch sử gửi" @click="historyOf = h"><History :size="14" /></button>
                  <button type="button" class="itg-btn" title="Sửa" @click="openEdit(h)"><Pencil :size="14" /></button>
                  <button type="button" class="itg-btn" :title="h.status === 'active' ? 'Tạm dừng' : 'Chạy lại'" @click="setStatus(h, h.status === 'active' ? 'disabled' : 'active')"><Pause v-if="h.status === 'active'" :size="14" /><Play v-else :size="14" /></button>
                  <button type="button" class="itg-btn pb-del" title="Xóa" @click="remove(h)"><Trash2 :size="14" /></button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <PostbackDialog v-model:open="dialog" :initial="initial" :campaigns="campaigns" :taken="taken" :saving="saving" @save="save" />

    <FormDialog :open="Boolean(test)" :title="`Gửi thử — ${test ? campaignOf(test.hook)?.name ?? test.hook.name : ''}`" description="HUB gửi một đơn mẫu (event=test, order_id=TEST-…) tới link." @update:open="(v: boolean) => { if (!v) test = null }">
      <div v-if="test" class="pb-test">
        <p class="itg-note" :class="test.res.ok ? 'itg-note--ok' : 'itg-note--bad'"><b>{{ test.res.ok ? `Link đã nhận (HTTP ${test.res.http_status})` : `Gửi không được: ${test.res.error}` }}</b></p>
        <div><small>{{ test.res.method }}</small><code>{{ test.res.url }}</code></div>
        <div v-if="test.res.body"><small>Body</small><code>{{ test.res.body }}</code></div>
        <div v-if="test.res.response"><small>Phản hồi</small><code>{{ test.res.response }}</code></div>
      </div>
    </FormDialog>

    <FormDialog :open="Boolean(historyOf)" :title="`Lịch sử gửi — ${historyOf ? campaignOf(historyOf)?.name ?? historyOf.name : ''}`" description="100 lượt gần nhất. Không nhận được HTTP 2xx thì HUB gửi lại sau 1 phút, 5 phút, 15 phút, 1 giờ, 3 giờ." size="lg" @update:open="(v: boolean) => { if (!v) historyOf = null }">
      <p v-if="history.data.value && !history.data.value.data.length" class="itg-muted">Chưa có đơn nào để gửi kể từ khi tạo postback.</p>
      <div v-else class="itg-table-wrap">
        <table class="itg-table">
          <thead><tr><th>Lúc</th><th>Đơn</th><th>Kết quả</th><th>Link đã gọi</th></tr></thead>
          <tbody>
            <tr v-for="d in historyPager.rows" :key="d.id">
              <td style="white-space: nowrap">{{ unixStamp(d.sent_at || d.created_at) }}</td>
              <td><code>{{ d.order_id }}</code><small>{{ statusLabel[d.status] ?? d.status }} · {{ d.event === "new" ? "đơn mới" : "đổi trạng thái" }}</small></td>
              <td>
                <span class="itg-badge" :class="d.sent_at ? 'itg-badge--ok' : d.attempts ? 'itg-badge--bad' : 'itg-badge--idle'"><i />{{ d.sent_at ? `HTTP ${d.http_status}` : d.attempts ? `Lỗi lần ${d.attempts}` : "Chờ gửi" }}</span>
                <small v-if="!d.sent_at && d.error">{{ d.error }}{{ d.attempts < 6 ? ` · gửi lại ${unixStamp(d.next_at)}` : " · đã dừng" }}</small>
              </td>
              <td><code class="pb-call">{{ d.url }}</code></td>
            </tr>
          </tbody>
        </table>
        <ListPager :pager="historyPager" />
      </div>
    </FormDialog>
  </div>
</template>
<style scoped>
.pb-top { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 12px; }
.pb-empty { display: grid; gap: 6px; justify-items: start; padding: 10px 2px; }
.pb-empty span { font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pb-url { display: block; max-width: 460px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pb-off td { opacity: .6; }
.pb-off td:last-child { opacity: 1; }
.pb-bad { color: #dc2626; font-weight: 700; }
.pb-actions { flex-wrap: nowrap; justify-content: flex-end; }
.pb-del:hover { color: #dc2626 !important; border-color: rgba(220, 38, 38, .4) !important; }
.pb-test { display: grid; gap: 8px; font-size: .84rem; }
.pb-test > div { display: grid; grid-template-columns: 70px minmax(0, 1fr); gap: 8px; }
.pb-test code { overflow-wrap: anywhere; }
.pb-call { display: block; max-width: 420px; max-height: 40px; overflow: hidden; font-size: .74rem !important; }
</style>
