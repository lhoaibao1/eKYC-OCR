<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Play, Send, Server, Webhook } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import "~/assets/integration.css"

// Tích hợp API → Môi trường test (owner, 2026-10-20: "Môi trường test là riêng chứ sao nằm chung trong Tài liệu"):
// real calls to the Partner API with the Partner's key (POST /integration/try) and test postbacks fired at the
// Partner's own links (POST /integration/postbacks/{id}/test). Test orders start with TEST- and are never stored.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const t = usePartnerTarget()
const ov = usePartnerIntegration()
const base = computed(() => ov.data.value?.data.base_url ?? "")
const hasKey = computed(() => Boolean(ov.data.value?.data.api_key))
const tab = ref<"api" | "postback">("api")

const statuses = [["pending", "Chờ duyệt"], ["hold", "Tạm giữ"], ["approved", "Đã duyệt"], ["paid", "Đã thanh toán"], ["rejected", "Từ chối"], ["cancelled", "Hủy"]]

// Gọi API
const since = new Date(Date.now() - 864e5).toISOString().slice(0, 10)
const calls = [
  { id: "ping", label: "Kiểm tra API key", path: "/ping", query: "" },
  { id: "campaigns", label: "Lấy chiến dịch & link", path: "/campaigns", query: "" },
  { id: "conversions", label: "Lấy đơn thật", path: "/conversions", query: `updated_from=${since}&limit=20` },
  { id: "test", label: "Lấy đơn test", path: "/conversions", query: "test=1&status=approved&sub1=test-click-123" },
]
const callId = ref("test")
const call = computed(() => calls.find((c) => c.id === callId.value)!)
const query = ref(call.value.query)
watch(callId, () => { query.value = call.value.query; tried.value = null })
type Tried = { url: string; status: number; ms: number; body: string }
const tried = ref<Tried | null>(null)
const trying = ref(false)
async function send() {
  trying.value = true
  try {
    tried.value = (await api<{ data: Tried }>(t.path("/api/v1/integration/try"), { method: "POST", body: { path: call.value.path, query: query.value } })).data
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gọi được") })
  } finally {
    trying.value = false
  }
}
const pretty = (s: string) => { try { return JSON.stringify(JSON.parse(s), null, 2) } catch { return s } }

// Bắn postback test
type Hook = { id: string; name: string; url: string; method: string; status: string }
const hooks = useQuery({ queryKey: computed(() => ["/api/v1/integration/postbacks", t.partner.value]), queryFn: () => api<{ data: Hook[] }>(t.path("/api/v1/integration/postbacks")), enabled: t.ready })
const hookId = ref("")
watch(() => hooks.data.value?.data, (l) => { if (l?.length && !l.some((h) => h.id === hookId.value)) hookId.value = l[0]!.id }, { immediate: true })
const event = ref<"new" | "status">("new")
const pbStatus = ref("approved")
const pbSub1 = ref("test-click-123")
type Fired = { url: string; method: string; http_status: number; response: string; ok: boolean; error?: string; body?: string }
const fired = ref<Fired | null>(null)
const firing = ref(false)
async function fire() {
  if (!hookId.value) return
  firing.value = true
  try {
    fired.value = (await api<{ data: Fired }>(t.path(`/api/v1/integration/postbacks/${hookId.value}/test`), { method: "POST", body: { status: pbStatus.value, sub1: pbSub1.value, event: event.value } })).data
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gửi được") })
  } finally {
    firing.value = false
  }
}
</script>
<template>
  <div class="itg">
    <PageHeader eyebrow="Tích hợp API" title="Môi trường test" description="Thử gọi API và bắn postback bằng đơn test trước khi chạy thật. Đơn test có mã bắt đầu bằng TEST-, không ghi vào HUB, không tính hoa hồng." />
    <PartnerPicker />
    <p v-if="ov.isError.value" class="itg-note itg-note--bad">{{ errorMessage(ov.error.value, "Không tải được thông tin") }}</p>
    <p v-else-if="t.asAdmin.value && !t.partner.value" class="itg-note itg-note--info">Chọn đối tác ở trên để thử bằng API key và postback của đối tác đó.</p>

    <template v-else-if="ov.data.value">
      <nav class="ts-tabs">
        <button type="button" class="ts-tab" :aria-pressed="tab === 'api'" @click="tab = 'api'"><Server :size="15" /> Gọi API</button>
        <button type="button" class="ts-tab" :aria-pressed="tab === 'postback'" @click="tab = 'postback'"><Webhook :size="15" /> Bắn postback test</button>
      </nav>

      <section v-if="tab === 'api'" class="nova-card itg-card ts">
        <p v-if="!hasKey" class="itg-note itg-note--bad">Chưa có API key. Tạo ở trang <NuxtLink :to="t.link('/integration')">API key</NuxtLink> rồi quay lại.</p>
        <template v-else>
          <div class="ts-picks">
            <button v-for="c in calls" :key="c.id" type="button" :aria-pressed="callId === c.id" @click="callId = c.id">{{ c.label }}</button>
          </div>
          <label class="ts-field">Đường dẫn
            <div class="ts-bar">
              <span class="ts-verb">GET</span>
              <code>{{ base }}{{ call.path }}?</code>
              <Input v-model="query" class="ts-q" placeholder="tham số, vd. updated_from=2026-10-19" />
              <Button type="button" :disabled="trying" @click="send"><Play :size="14" /> Gửi</Button>
            </div>
          </label>
          <p v-if="callId === 'test'" class="itg-muted ts-hint">Đổi <code>status</code> và <code>sub1</code> trong tham số để xem đơn test ở trạng thái khác.</p>
          <template v-if="tried">
            <p class="ts-meta"><span :class="tried.status < 300 ? 'is-ok' : 'is-bad'">HTTP {{ tried.status }}</span> · {{ tried.ms }} ms · <code>{{ tried.url }}</code></p>
            <pre class="ts-out"><code>{{ pretty(tried.body) }}</code></pre>
          </template>
        </template>
      </section>

      <section v-else class="nova-card itg-card ts">
        <p v-if="hooks.data.value && !hooks.data.value.data.length" class="itg-note itg-note--info">Chưa có postback. Tạo ở trang <NuxtLink :to="t.link('/integration/postbacks')">Postback</NuxtLink> rồi quay lại.</p>
        <template v-else>
          <div class="ts-grid">
            <label class="ts-field">Postback<select v-model="hookId" class="ts-input"><option v-for="h in hooks.data.value?.data ?? []" :key="h.id" :value="h.id">{{ h.name }} — {{ h.method }}</option></select></label>
            <label class="ts-field">Sự kiện<select v-model="event" class="ts-input"><option value="new">new — đơn mới</option><option value="status">status — đổi trạng thái</option></select></label>
            <label class="ts-field">Trạng thái đơn<select v-model="pbStatus" class="ts-input"><option v-for="[k, n] in statuses" :key="k" :value="k">{{ k }} — {{ n }}</option></select></label>
            <label class="ts-field">sub1 (mã click của bạn)<Input v-model="pbSub1" maxlength="100" /></label>
          </div>
          <p v-if="hooks.data.value?.data.find((h) => h.id === hookId)" class="itg-muted ts-hint">Link nhận: <code>{{ hooks.data.value?.data.find((h) => h.id === hookId)?.url }}</code></p>
          <div><Button type="button" :disabled="!hookId || firing" @click="fire"><Send :size="14" /> Bắn postback test</Button></div>
          <template v-if="fired">
            <p class="ts-meta"><span :class="fired.ok ? 'is-ok' : 'is-bad'">{{ fired.ok ? `Link đã nhận · HTTP ${fired.http_status}` : `Không gửi được: ${fired.error}` }}</span></p>
            <pre class="ts-out"><code>{{ fired.method }} {{ fired.url }}{{ fired.body ? "\n\n" + pretty(fired.body) : "" }}{{ fired.response ? "\n\n→ " + fired.response : "" }}</code></pre>
          </template>
        </template>
      </section>
    </template>
  </div>
</template>
<style scoped>
.ts-tabs { display: flex; flex-wrap: wrap; gap: 6px; padding: 0 !important; border: 0 !important; background: none !important; box-shadow: none !important; }
.ts-tabs button { display: inline-flex; align-items: center; gap: 7px; height: 40px; padding: 0 16px; border-radius: 10px; border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-surface, transparent); color: inherit; font: inherit; font-size: .9rem; font-weight: 600; cursor: pointer; }
.ts-tabs button[aria-pressed="true"] { border-color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 9%, transparent); color: var(--hub-accent, #6d4aff); }
.ts { display: grid; gap: 14px; }
.ts-picks { display: flex; flex-wrap: wrap; gap: 6px; }
.ts-picks button { height: 34px; padding: 0 12px; border-radius: 9px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .86rem; font-weight: 600; cursor: pointer; }
.ts-picks button[aria-pressed="true"] { border-color: var(--hub-accent, #6d4aff); color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 7%, transparent); }
.ts-field { display: grid; gap: 5px; font-size: .8rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.ts-bar { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; color: var(--hub-text, inherit); }
.ts-bar > code { min-width: 0; font-size: .86rem; overflow-wrap: anywhere; }
.ts-q { flex: 1; min-width: 220px; }
.ts-verb { padding: 2px 8px; border-radius: 6px; background: #16a34a; color: #fff; font-size: .72rem; font-weight: 800; }
.ts-hint { margin: 0; font-size: .84rem; }
.ts-hint code, .ts-meta code { overflow-wrap: anywhere; }
.ts-meta { margin: 0; font-size: .86rem; }
.ts-out { max-height: 460px; margin: 0; padding: 14px 16px; border-radius: 12px; background: #16142b; color: #e9e7ff; overflow: auto; font-size: .8rem; line-height: 1.55; }
.ts-out code { background: none !important; color: inherit; white-space: pre; }
.ts-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.ts-input { height: 40px; padding: 0 10px; border-radius: 10px; border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-surface, #fff); color: var(--hub-text, inherit); font: inherit; font-size: .9rem; font-weight: 400; }
.is-ok { color: #16a34a; font-weight: 700; }
.is-bad { color: #dc2626; font-weight: 700; }
@media (max-width: 767px) { .ts-grid { grid-template-columns: 1fr; } .ts-q { min-width: 0; width: 100%; } }
</style>
