<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Download, Play, RefreshCw } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { pullNow, pullSummary } from "~/lib/pullNow"
import { ago, hubStatusLabel, stamp, type IntegrationRow } from "~/lib/integration"
import { toast } from "~/stores/toast"
import "~/assets/integration.css"

// Test API đối tác (owner, 2026-10-19): read the partner's API with the stored key and the project's config, then
// show order by order what the sync would do. Read-only: no orders, no status map changes (integration_tools.go).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const route = useRoute()
const list = useQuery({ queryKey: ["/api/v1/order-sources"], queryFn: () => api<{ data: IntegrationRow[] }>("/api/v1/order-sources") })
const withApi = computed(() => (list.data.value?.data ?? []).filter((r) => r.sync_source))
const options = computed(() => withApi.value.map((r) => ({ value: r.project_id, label: `${r.project}${r.code ? ` · ${r.code}` : ""}` })))
const project = ref(typeof route.query.project === "string" ? route.query.project : "")
watch(project, (p) => navigateTo({ query: { ...route.query, project: p || undefined } }, { replace: true }))
const row = computed(() => withApi.value.find((r) => r.project_id === project.value))
const days = ref(2)

type Row = { time?: string; order_id: string; raw_status: string; status: string; sale: number; payout: number; member_code?: string; member?: string; outcome: string; note?: string }
type Result = {
  source: string; endpoint: string; from: string; to: string; ms: number; error?: string; fetched: number
  statuses: Record<string, number>; unmapped: string[]; new: number; changed: number; same: number; matched: number
  unknown: string[]; no_code: number; rows: Row[]; sync_on: boolean; last_run?: string; last_note?: string; member_sub?: string
}
const result = ref<Result | null>(null)
const running = ref(false)
watch(project, () => { result.value = null })
async function run() {
  if (!project.value || running.value) return
  running.value = true
  try {
    result.value = (await api<{ data: Result }>(`/api/v1/projects/${project.value}/sync/test`, { method: "POST", body: { days: days.value } })).data
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gọi được API đối tác") })
  } finally {
    running.value = false
  }
}
// Kéo đơn ngay (owner, 2026-11-13, sync_tren_web): next to the preview, the real pull of the chosen project.
const { feature } = useFeatures()
const syncWeb = computed(() => feature("sync_tren_web"))
const onUat = import.meta.client && location.host.startsWith("uat-")
const pulling = ref(false)
const pullLine = ref("")
watch(project, () => { pullLine.value = "" })
async function pull() {
  if (!project.value || pulling.value) return
  pulling.value = true
  pullLine.value = ""
  try {
    const res = await pullNow(project.value)
    pullLine.value = pullSummary(res)
    toast({ tone: res.failed ? "error" : "success", title: pullLine.value })
    await list.refetch()
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, err instanceof Error ? err.message : "Không kéo được đơn") })
  } finally {
    pulling.value = false
  }
}
const outcome: Record<string, [string, string]> = { new: ["Mới — sẽ thêm", "ok"], change: ["Sẽ cập nhật", "warn"], same: ["Đã có, không đổi", "idle"], locked: ["Đơn đã chốt bị đổi", "bad"], error: ["Không nhập được", "bad"] }
const statusList = computed(() => Object.entries(result.value?.statuses ?? {}).sort((a, b) => b[1] - a[1]))
</script>
<template>
  <div class="itg">
    <PageHeader v-if="syncWeb" eyebrow="Dự án · nguồn đơn" title="Xem trước API nhà quảng cáo" description="Xem trước (không ghi): đọc API của nhà quảng cáo bằng key và cấu hình đang lưu, xem từng đơn sẽ vào HUB thế nào. Kéo đơn ngay: kéo đơn thật về HUB như lượt đồng bộ tự động." />
    <PageHeader v-else eyebrow="Dự án · nguồn đơn" title="Test API nhà quảng cáo" description="Gọi API của nhà quảng cáo bằng key và cấu hình đang lưu, xem từng đơn sẽ vào HUB thế nào. Chỉ đọc: không ghi đơn, không đổi cấu hình." />
    <SourceTabs />

    <section class="nova-card itg-card">
      <div class="itg-bar">
        <label>Dự án đọc API<Combobox v-model="project" :options="options" placeholder="Chọn dự án" /></label>
        <div class="itg-seg" aria-label="Khoảng thời gian">
          <button v-for="d in [1, 2, 7]" :key="d" type="button" :aria-pressed="days === d" @click="days = d">{{ d === 1 ? "24 giờ" : `${d} ngày` }}</button>
        </div>
        <Button type="button" :disabled="!project || running || onUat" @click="run"><Play :size="15" /> {{ syncWeb ? "Xem trước (không ghi)" : "Gọi thử API" }}</Button>
        <Button v-if="syncWeb && row?.sync_on" type="button" variant="outline" :disabled="pulling || onUat" @click="pull"><Download :size="15" /> Kéo đơn ngay</Button>
      </div>
      <p v-if="pullLine" class="itg-note itg-note--ok" style="margin-top: 10px">{{ pullLine }}</p>
      <p v-if="syncWeb && onUat" class="itg-muted" style="margin-top: 10px">UAT không gọi API đối tác: Xem trước và Kéo đơn ngay chỉ chạy trên Prod.</p>
      <p v-if="list.data.value && !withApi.length" class="itg-muted" style="margin-top: 10px">Chưa có dự án nào đọc API đối tác.</p>
      <div v-if="row" class="at-sync">
        <span class="itg-chip" :class="{ 'itg-chip--off': !row.sync_on }">Đồng bộ tự động {{ row.sync_on ? "đang bật, 2–3 phút một lượt" : "đang tắt" }}</span>
        <span class="itg-muted" :title="stamp(row.sync_last_run)">Lượt gần nhất {{ ago(row.sync_last_run) }}<template v-if="row.sync_note">: {{ row.sync_note }}</template></span>
      </div>
    </section>

    <template v-if="result">
      <p v-if="result.error" class="itg-note itg-note--bad"><b>Gọi API lỗi</b> sau {{ result.ms }} ms: {{ result.error }}<br /><small>{{ result.endpoint }}</small></p>
      <template v-else>
        <p class="itg-note itg-note--ok"><b>Kết nối được.</b> {{ result.endpoint }} trả {{ result.fetched.toLocaleString("vi-VN") }} đơn trong {{ result.ms.toLocaleString("vi-VN") }} ms ({{ stamp(result.from) }} → {{ stamp(result.to) }}).</p>
        <div class="itg-kpis">
          <div class="itg-kpi"><span>Đơn đối tác trả về</span><b>{{ result.fetched.toLocaleString("vi-VN") }}</b></div>
          <div class="itg-kpi itg-kpi--ok"><span>Chưa có trong HUB</span><b>{{ result.new }}</b><small>Lượt đồng bộ tới sẽ thêm</small></div>
          <div class="itg-kpi itg-kpi--warn"><span>Sẽ cập nhật</span><b>{{ result.changed }}</b><small>Đổi trạng thái / giá trị</small></div>
          <div class="itg-kpi"><span>Đã có, không đổi</span><b>{{ result.same }}</b></div>
          <div class="itg-kpi"><span>Khớp thành viên</span><b>{{ result.matched }}/{{ result.fetched }}</b><small v-if="result.member_sub">theo trường <code>{{ result.member_sub }}</code></small></div>
        </div>
        <p v-if="result.unmapped.length" class="itg-note itg-note--warn"><b>Trạng thái đối tác chưa gán:</b> {{ result.unmapped.join(", ") }}. Đồng bộ sẽ tạm xếp vào Chờ duyệt; gán ở tab <NuxtLink :to="`/partner/projects/${project}?tab=statuses`">Trạng thái</NuxtLink> của chiến dịch.</p>
        <p v-if="result.unknown.length" class="itg-note itg-note--warn"><b>Mã thành viên không khớp ai:</b> {{ result.unknown.join(", ") }}. Đơn vẫn vào nhưng chưa gán thành viên.</p>
        <p v-if="result.no_code" class="itg-note itg-note--warn"><b>{{ result.no_code }} đơn không mang mã thành viên</b> (đối tác không trả lại <code>{{ result.member_sub }}</code>).</p>
        <section v-if="statusList.length" class="nova-card itg-card">
          <h2>Trạng thái sau khi đổi sang HUB</h2>
          <div class="at-stat"><span v-for="[k, n] in statusList" :key="k" class="itg-chip">{{ hubStatusLabel[k] ?? k }} · {{ n }}</span></div>
        </section>
        <section v-if="result.rows.length" class="nova-card itg-card">
          <h2>Đơn mới nhất ({{ result.rows.length }}{{ result.fetched > result.rows.length ? ` / ${result.fetched}` : "" }})</h2>
          <div class="itg-table-wrap">
            <table class="itg-table">
              <thead><tr><th>Thời gian</th><th>Mã đơn</th><th>Trạng thái đối tác → HUB</th><th class="num">Giá trị</th><th class="num">Đối tác trả</th><th>Thành viên</th><th>Đồng bộ sẽ</th></tr></thead>
              <tbody>
                <tr v-for="r in result.rows" :key="r.order_id">
                  <td>{{ stamp(r.time) || "—" }}</td>
                  <td><code>{{ r.order_id }}</code></td>
                  <td>{{ r.raw_status || "—" }} → <b>{{ hubStatusLabel[r.status] ?? (r.status || "?") }}</b></td>
                  <td class="num">{{ formatMinor(r.sale) }}</td>
                  <td class="num">{{ formatMinor(r.payout) }}</td>
                  <td>{{ r.member || "—" }}<small v-if="r.member_code">{{ r.member_code }}</small></td>
                  <td><span class="itg-badge" :class="`itg-badge--${outcome[r.outcome]?.[1] ?? 'idle'}`"><i />{{ outcome[r.outcome]?.[0] ?? r.outcome }}</span><small v-if="r.note">{{ r.note }}</small></td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
        <p v-else class="itg-muted">Đối tác không trả đơn nào trong khoảng này. Thử khoảng dài hơn.</p>
      </template>
      <div><button type="button" class="itg-btn" :disabled="running" @click="run"><RefreshCw :size="14" /> Gọi lại</button></div>
    </template>
  </div>
</template>
<style scoped>
.at-sync { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; margin-top: 12px; }
.at-stat { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
</style>
