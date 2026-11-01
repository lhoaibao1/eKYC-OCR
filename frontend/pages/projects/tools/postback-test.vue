<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Check, ClipboardPaste, Copy, Play, Plus, RotateCcw, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { parseLink } from "~/lib/affiliate/partnerLink"
import { hubStatusLabel, postbackCore, postbackLink, stamp, type IntegrationRow, type ProjectIntegration } from "~/lib/integration"
import { toast } from "~/stores/toast"
import "~/assets/integration.css"

// Thử postback (owner, 2026-10-19): type — or paste — what the partner would send and run it through HUB's real
// postback steps without recording anything (POST /campaigns/{id}/postback-test rolls the run back). Shows what the
// partner would get back and what would happen to the order.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const route = useRoute()
const list = useQuery({ queryKey: ["/api/v1/order-sources"], queryFn: () => api<{ data: IntegrationRow[] }>("/api/v1/order-sources") })
const campaigns = computed(() => (list.data.value?.data ?? []).filter((r) => r.campaign_id))
const options = computed(() => campaigns.value.map((r) => ({ value: r.campaign_id!, label: `${r.project}${r.code ? ` · ${r.code}` : ""}` })))
const cid = ref(typeof route.query.campaign === "string" ? route.query.campaign : "")
watch(cid, (c) => navigateTo({ query: { ...route.query, campaign: c || undefined } }, { replace: true }))
const row = computed(() => campaigns.value.find((r) => r.campaign_id === cid.value))
const pid = computed(() => row.value?.project_id ?? "")

const integ = useQuery({
  queryKey: computed(() => ["/api/v1/projects", pid.value, "integration"]),
  queryFn: () => api<{ data: ProjectIntegration }>(`/api/v1/projects/${pid.value}/integration`),
  enabled: computed(() => Boolean(pid.value)),
})
const link = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", cid.value, "postback-link"]),
  queryFn: () => api<{ data: { token: string; base: string } }>(`/api/v1/campaigns/${cid.value}/postback-link`),
  enabled: computed(() => Boolean(cid.value)),
})
const camp = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", cid.value]),
  queryFn: () => api<{ data: Record<string, unknown> }>(`/api/v1/campaigns/${cid.value}`),
  enabled: computed(() => Boolean(cid.value)),
})
const events = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", cid.value, "postbacks"]),
  queryFn: () => api<{ data: { id: string; result: string; error: string; raw: string; created_at: string }[] }>(`/api/v1/campaigns/${cid.value}/postbacks`),
  enabled: computed(() => Boolean(cid.value)),
})
const clickParam = computed(() => parseLink(String(camp.data.value?.data.destination_url ?? "")).params.find((p) => p.value === "click_id")?.name || "")
const url = computed(() => postbackLink(link.data.value?.data.base ?? "", link.data.value?.data.token ?? "", integ.data.value?.data, clickParam.value))

type Result = {
  outcome: "created" | "updated" | "unchanged" | "refused" | "invalid" | "test" | "sync"; http_status: number; message?: string
  order?: { external_order_id?: string; status?: string; biz_status?: string; sale_amount?: number; advertiser_payout?: number; click_id?: string; click_found?: boolean; member?: string }
  existing?: { status: string; sale_amount: number; publisher_commission: number; created_at: string }
  publisher_commission?: number
}
const result = ref<Result | null>(null)
// The form: one line per parameter the partner sends, under the partner's own name.
type Line = { name: string; value: string; label?: string; hint?: string }
const lines = ref<Line[]>([])
function reset() {
  const d = integ.data.value?.data
  const out: Line[] = postbackCore.map((c) => ({ name: c.key, value: "", label: c.label, hint: d?.fields?.[c.key] ? `đối tác gửi tên ${d.fields[c.key]}` : "" }))
  for (const p of d?.parameters ?? []) if (!out.some((l) => l.name === p.name)) out.push({ name: p.name, value: "", hint: `macro ${p.macro}` })
  lines.value = out
  result.value = null
}
watch(() => [integ.data.value, cid.value], reset, { immediate: true })
const statusWords = computed(() => {
  const d = integ.data.value?.data
  return [...new Set([...Object.keys(d?.status ?? {}), ...Object.keys(d?.builtin_status ?? {})])].slice(0, 40)
})

// Paste a postback link, a query string or the JSON body the partner sent (e.g. from "Postback nhận gần đây").
const paste = ref("")
function fill(text: string) {
  const t = text.trim()
  let pairs: [string, string][] = []
  try {
    if (t.startsWith("{")) pairs = Object.entries(JSON.parse(t) as Record<string, unknown>).map(([k, v]) => [k, typeof v === "object" ? JSON.stringify(v) : String(v ?? "")])
    else pairs = [...new URLSearchParams(t.includes("?") ? t.slice(t.indexOf("?") + 1) : t)]
  } catch {
    toast({ tone: "error", title: "Không đọc được nội dung dán vào" })
    return
  }
  if (!pairs.length) return
  for (const l of lines.value) l.value = ""
  for (const [k, v] of pairs) {
    const hit = lines.value.find((l) => l.name === k)
    if (hit) hit.value = v
    else lines.value.push({ name: k, value: v })
  }
  result.value = null
  toast({ tone: "success", title: `Đã điền ${pairs.length} tham số` })
}

const running = ref(false)
async function run() {
  const params: Record<string, string> = {}
  for (const l of lines.value) if (l.name.trim() && l.value.trim()) params[l.name.trim()] = l.value.trim()
  if (!Object.keys(params).length) {
    toast({ tone: "error", title: "Nhập ít nhất mã đơn và trạng thái" })
    return
  }
  running.value = true
  try {
    result.value = (await api<{ data: Result }>(`/api/v1/campaigns/${cid.value}/postback-test`, { method: "POST", body: { params } })).data
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không chạy thử được") })
  } finally {
    running.value = false
  }
}
const verdict: Record<string, [string, string]> = {
  created: ["Sẽ tạo đơn mới", "ok"], updated: ["Sẽ cập nhật đơn đã có", "ok"], unchanged: ["Đơn đã có, không đổi gì", "idle"],
  refused: ["Bị từ chối", "bad"], invalid: ["Postback không hợp lệ", "bad"], test: ["Postback thử của đối tác", "warn"],
  sync: ["Nhận, chạy đồng bộ API ngay", "ok"],
}
const copied = ref(false)
async function copyUrl() {
  try {
    await navigator.clipboard.writeText(url.value)
    copied.value = true
    setTimeout(() => (copied.value = false), 1500)
  } catch {
    toast({ tone: "error", title: "Không sao chép được" })
  }
}
const evTone = (r: string) => (r === "accepted" ? "ok" : r === "test" ? "warn" : "bad")
const evLabel = (r: string) => ({ accepted: "Nhận", test: "Thử", rejected: "Từ chối", conflict: "Xung đột" } as Record<string, string>)[r] ?? r
</script>
<template>
  <div class="itg">
    <PageHeader eyebrow="Dự án · nguồn đơn" title="Thử postback nhận đơn" description="Nhập hoặc dán đúng nội dung đối tác gửi, HUB chạy qua toàn bộ các bước nhận postback thật rồi hủy: không ghi đơn, không ghi nhật ký. Thấy ngay đối tác nhận phản hồi gì và đơn sẽ ra sao." />
    <SourceTabs />

    <section class="nova-card itg-card">
      <div class="itg-bar"><label>Chiến dịch<Combobox v-model="cid" :options="options" placeholder="Chọn chiến dịch" /></label></div>
      <template v-if="cid">
        <h3 class="pt-h3">Link postback đưa đối tác</h3>
        <div v-if="url" class="itg-url"><code>{{ url }}</code><button type="button" title="Sao chép" @click="copyUrl"><Check v-if="copied" :size="15" /><Copy v-else :size="15" /></button></div>
        <p v-else-if="link.data.value" class="itg-note itg-note--warn">Chiến dịch chưa có link postback. Tạo ở <NuxtLink :to="`/partner/projects/${pid}?tab=postback`">Chiến dịch → Postback</NuxtLink>.</p>
        <p class="itg-muted" style="margin-top: 6px">GET (tham số trên link) hoặc POST JSON đều được. Đối tác dùng tên tham số riêng của họ cũng nhận, theo cấu hình của dự án.</p>
      </template>
    </section>

    <div v-if="cid" class="pt-grid">
      <section class="nova-card itg-card">
        <h2>Nội dung postback</h2>
        <p class="itg-muted">Tên bên trái là tên tham số đối tác gửi. Bỏ trống ô nào thì coi như đối tác không gửi.</p>
        <details class="pt-paste">
          <summary><ClipboardPaste :size="14" /> Dán link / chuỗi tham số / JSON đối tác gửi</summary>
          <Textarea v-model="paste" rows="3" placeholder="https://…/postbacks/pb_…?click_id=clk_…&external_order_id=…&status=approved   hoặc   {&quot;order_id&quot;: &quot;…&quot;}" />
          <button type="button" class="itg-btn" :disabled="!paste.trim()" @click="fill(paste)">Điền vào form</button>
        </details>
        <div class="pt-lines">
          <div v-for="(l, i) in lines" :key="i" class="pt-line">
            <div class="pt-name">
              <Input v-if="!l.label" v-model="l.name" placeholder="tên tham số" />
              <template v-else><b>{{ l.label }}</b><code>{{ l.name }}</code></template>
              <small v-if="l.hint">{{ l.hint }}</small>
            </div>
            <Input v-model="l.value" :list="l.name === 'status' ? 'pt-status' : undefined" :placeholder="l.name === 'status' ? 'vd. approved' : l.name === 'click_id' ? 'clk_…' : ''" />
            <button v-if="!l.label" type="button" class="pt-x" :aria-label="`Bỏ ${l.name}`" @click="lines.splice(i, 1)"><Trash2 :size="15" /></button>
            <span v-else />
          </div>
          <datalist id="pt-status"><option v-for="w in statusWords" :key="w" :value="w" /></datalist>
        </div>
        <div class="pt-foot">
          <button type="button" class="itg-btn" @click="lines.push({ name: '', value: '' })"><Plus :size="14" /> Thêm tham số</button>
          <button type="button" class="itg-btn" @click="reset"><RotateCcw :size="14" /> Làm lại</button>
          <Button type="button" :disabled="running" @click="run"><Play :size="15" /> Chạy thử (không ghi)</Button>
        </div>
      </section>

      <section class="nova-card itg-card pt-result">
        <h2>Kết quả</h2>
        <p v-if="!result" class="itg-muted">Chạy thử để xem đối tác nhận phản hồi gì và đơn sẽ ra sao.</p>
        <template v-else>
          <div class="pt-verdict">
            <span class="itg-badge" :class="`itg-badge--${verdict[result.outcome]?.[1]}`"><i />{{ verdict[result.outcome]?.[0] }}</span>
            <span class="pt-http" :class="result.http_status === 200 ? 'is-ok' : 'is-bad'">Đối tác nhận HTTP {{ result.http_status }}</span>
          </div>
          <p v-if="result.message" class="itg-note" :class="result.outcome === 'sync' ? 'itg-note--info' : result.outcome === 'test' ? 'itg-note--warn' : 'itg-note--bad'">{{ result.message }}</p>
          <dl v-if="result.order && result.outcome !== 'sync'" class="pt-dl">
            <div><dt>Mã đơn</dt><dd><code>{{ result.order.external_order_id || "—" }}</code></dd></div>
            <div><dt>Trạng thái HUB</dt><dd><b>{{ hubStatusLabel[result.order.status ?? ""] ?? (result.order.status || "—") }}</b><template v-if="result.order.biz_status"> · {{ result.order.biz_status }}</template></dd></div>
            <div><dt>Giá trị đơn</dt><dd>{{ formatMinor(result.order.sale_amount ?? 0) }}</dd></div>
            <div v-if="result.order.advertiser_payout != null"><dt>Đối tác trả</dt><dd>{{ formatMinor(result.order.advertiser_payout) }}</dd></div>
            <div><dt>Mã click</dt><dd><code v-if="result.order.click_id">{{ result.order.click_id }}</code><template v-else>—</template><small v-if="result.order.click_id" :class="result.order.click_found ? 'is-ok' : 'is-bad'">{{ result.order.click_found ? "có trong HUB" : "không tìm thấy click này trong chiến dịch" }}</small></dd></div>
            <div><dt>Thành viên</dt><dd>{{ result.order.member || "Chưa xác định được" }}</dd></div>
            <div v-if="result.publisher_commission != null"><dt>Hoa hồng thành viên</dt><dd><b>{{ formatMinor(Number(result.publisher_commission) || 0) }}</b></dd></div>
          </dl>
          <p v-if="result.existing" class="itg-note itg-note--info">Đơn này đã có trong HUB từ {{ stamp(result.existing.created_at) }}: {{ hubStatusLabel[result.existing.status] ?? result.existing.status }}, {{ formatMinor(result.existing.sale_amount) }}, hoa hồng {{ formatMinor(result.existing.publisher_commission) }}.</p>
          <p class="itg-muted">Chạy thử không ghi gì: đơn, hoa hồng và nhật ký postback đều giữ nguyên.</p>
        </template>
      </section>
    </div>

    <section v-if="cid" class="nova-card itg-card">
      <h2>Postback nhận gần đây</h2>
      <p class="itg-muted">50 lượt mới nhất đối tác thật sự bắn về chiến dịch này. Bấm “Thử lại” để nạp nội dung vào form.</p>
      <p v-if="events.data.value && !events.data.value.data.length" class="itg-muted" style="margin-top: 8px">Chưa nhận postback nào.</p>
      <div v-else class="itg-table-wrap" style="margin-top: 8px">
        <table class="itg-table">
          <thead><tr><th>Lúc</th><th>Kết quả</th><th>Nội dung</th><th /></tr></thead>
          <tbody>
            <tr v-for="e in (events.data.value?.data ?? []).slice(0, 50)" :key="e.id">
              <td style="white-space: nowrap">{{ stamp(e.created_at) }}</td>
              <td><span class="itg-badge" :class="`itg-badge--${evTone(e.result)}`"><i />{{ evLabel(e.result) }}</span><small v-if="e.error" class="pt-err">{{ e.error }}</small></td>
              <td><code class="pt-raw">{{ e.raw }}</code></td>
              <td><button type="button" class="itg-btn" :disabled="!e.raw" @click="fill(e.raw)">Thử lại</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>
<style scoped>
.pt-h3 { margin: 14px 0 6px; font-size: .9rem; font-weight: 700; }
.pt-grid { display: grid; grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr); gap: 16px; align-items: start; }
.pt-paste { margin: 12px 0 4px; }
.pt-paste summary { display: inline-flex; align-items: center; gap: 6px; font-size: .85rem; font-weight: 600; color: var(--hub-accent, #6d4aff); cursor: pointer; }
.pt-paste[open] { display: grid; gap: 8px; }
.pt-paste .itg-btn { justify-self: start; }
.pt-lines { display: grid; gap: 8px; margin-top: 12px; }
.pt-line { display: grid; grid-template-columns: minmax(150px, 220px) minmax(0, 1fr) 30px; align-items: center; gap: 10px; }
.pt-name { display: grid; gap: 1px; min-width: 0; }
.pt-name b { font-size: .84rem; font-weight: 600; }
.pt-name code { justify-self: start; }
.pt-name small { font-size: .72rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pt-x { display: grid; place-items: center; width: 30px; height: 30px; border: 0; border-radius: 8px; background: transparent; color: var(--hub-muted, #6b7280); cursor: pointer; }
.pt-x:hover { color: #dc2626; }
.pt-foot { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 14px; }
.pt-foot > button:last-child { margin-left: auto; }
.pt-result { display: grid; gap: 12px; align-content: start; }
.pt-verdict { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
.pt-http { font-size: .8rem; font-weight: 700; }
.is-ok { color: #16a34a; }
.is-bad { color: #dc2626; }
.pt-dl { display: grid; grid-template-columns: 1fr 1fr; gap: 10px 16px; margin: 0; }
.pt-dl div { display: grid; gap: 2px; min-width: 0; }
.pt-dl dt { font-size: .74rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pt-dl dd { margin: 0; font-size: .9rem; overflow-wrap: anywhere; }
.pt-dl small { display: block; font-size: .74rem; }
.pt-err { overflow-wrap: anywhere; max-width: 260px; }
.pt-raw { display: block; max-width: 640px; max-height: 64px; overflow: hidden; font-size: .76rem !important; }
@media (max-width: 1100px) { .pt-grid { grid-template-columns: 1fr; } }
@media (max-width: 767px) {
  .pt-line { grid-template-columns: 1fr 30px; }
  .pt-line > :nth-child(2) { grid-column: 1; }
  .pt-dl { grid-template-columns: 1fr; }
}
</style>
