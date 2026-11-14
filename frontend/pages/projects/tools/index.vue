<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Search, Target, Zap } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { ago, healthOf, stamp, type IntegrationRow } from "~/lib/integration"
import "~/assets/integration.css"

// Kết nối đối tác (owner, 2026-10-19): every project, how its orders reach HUB (partner postback and/or HUB reading
// the partner's API) and whether that is working now, with the tools one click away.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const query = useQuery({ queryKey: ["/api/v1/order-sources"], queryFn: () => api<{ data: IntegrationRow[] }>("/api/v1/order-sources"), refetchInterval: 60_000 })
const q = ref("")
const filter = ref<"all" | "bad" | "warn" | "ok" | "idle">("all")
const fold = (s: string) => s.normalize("NFD").replace(/[̀-ͯ]/g, "").replace(/đ/g, "d").toLowerCase()
const order = { bad: 0, warn: 1, ok: 2, idle: 3 }
const rows = computed(() => (query.data.value?.data ?? []).map((r) => ({ ...r, health: healthOf(r) })).sort((a, b) => order[a.health.tone] - order[b.health.tone] || a.project.localeCompare(b.project, "vi")))
const count = (tone: string) => rows.value.filter((r) => r.health.tone === tone).length
const shown = computed(() => rows.value.filter((r) => (filter.value === "all" || r.health.tone === filter.value) && (!q.value.trim() || fold(`${r.project} ${r.advertiser} ${r.code ?? ""} ${r.partner ?? ""}`).includes(fold(q.value.trim())))))
const { feature } = useFeatures()
const sourceLabel = (s?: string) => (s === "accesstrade" ? "API ACCESSTRADE" : s === "json" ? "API đối tác" : "")
</script>
<template>
  <div class="itg">
    <PageHeader eyebrow="Dự án · nguồn đơn" title="Tình trạng nguồn đơn" description="Mỗi dự án nhận đơn từ nhà quảng cáo qua đâu (họ bắn postback, hoặc HUB đọc API của họ) và đang chạy ổn không. Tự cập nhật mỗi phút." />
    <SourceTabs />

    <div class="itg-kpis">
      <button type="button" class="itg-kpi" :aria-pressed="filter === 'all'" @click="filter = 'all'"><span>Dự án</span><b>{{ rows.length }}</b><small>Bấm để xem tất cả</small></button>
      <button type="button" class="itg-kpi itg-kpi--bad" :aria-pressed="filter === 'bad'" @click="filter = 'bad'"><span>Lỗi</span><b>{{ count("bad") }}</b><small>Không nhận được đơn</small></button>
      <button type="button" class="itg-kpi itg-kpi--warn" :aria-pressed="filter === 'warn'" @click="filter = 'warn'"><span>Cần xem</span><b>{{ count("warn") }}</b><small>Có đơn lỗi / bị từ chối</small></button>
      <button type="button" class="itg-kpi itg-kpi--ok" :aria-pressed="filter === 'ok'" @click="filter = 'ok'"><span>Ổn</span><b>{{ count("ok") }}</b><small>Đang nhận đơn bình thường</small></button>
      <button type="button" class="itg-kpi" :aria-pressed="filter === 'idle'" @click="filter = 'idle'"><span>Chưa nhận đơn</span><b>{{ count("idle") }}</b><small>7 ngày không có gì</small></button>
    </div>

    <section class="nova-card itg-card">
      <div class="itg-bar" style="margin-bottom: 10px">
        <label class="ov-search"><Search :size="16" /><Input v-model="q" placeholder="Tìm dự án, đối tác, mã chiến dịch" /></label>
      </div>
      <p v-if="query.isError.value" class="itg-note itg-note--bad">Không tải được danh sách kết nối.</p>
      <div v-else class="itg-table-wrap">
        <table class="itg-table ov-table">
          <thead>
            <tr><th>Dự án</th><th>Tình trạng</th><th>Postback (7 ngày)</th><th>Đọc API đối tác</th><th class="num">Đơn 24h</th><th class="num">Đơn 7 ngày</th><th /></tr>
          </thead>
          <tbody>
            <tr v-for="r in shown" :key="r.project_id + (r.campaign_id ?? '')">
              <td>
                <NuxtLink :to="`/partner/projects/${r.project_id}`" class="ov-name">{{ r.project }}</NuxtLink>
                <small>{{ r.advertiser }}<template v-if="r.code"> · <code>{{ r.code }}</code></template><template v-if="!r.campaign_on && r.campaign_id"> · chiến dịch tắt</template></small>
              </td>
              <td>
                <span class="itg-badge" :class="`itg-badge--${r.health.tone}`"><i />{{ r.health.label }}</span>
                <small v-for="(why, i) in r.health.reasons.slice(0, 2)" :key="i" class="ov-why">{{ why }}</small>
              </td>
              <td>
                <template v-if="r.postback_ok_7d || r.postback_err_7d || r.postback_test_7d">
                  <span class="ov-pb"><b class="ov-ok">{{ r.postback_ok_7d }}</b> nhận<template v-if="r.postback_err_7d"> · <b class="ov-bad">{{ r.postback_err_7d }}</b> từ chối</template><template v-if="r.postback_test_7d"> · {{ r.postback_test_7d }} thử</template></span>
                  <small>Lần cuối {{ ago(r.postback_last_at) }}</small>
                </template>
                <template v-else>
                  <span class="itg-chip itg-chip--off">Chưa nhận</span>
                  <small>{{ r.postback_link ? "Đã có link postback" : "Chưa tạo link postback" }}</small>
                </template>
              </td>
              <td>
                <template v-if="r.sync_source">
                  <span class="itg-chip" :class="{ 'itg-chip--off': !r.sync_on }">{{ sourceLabel(r.sync_source) }} · {{ r.sync_on ? "bật" : "tắt" }}</span>
                  <small v-if="r.sync_last_run" :title="stamp(r.sync_last_run)">Chạy {{ ago(r.sync_last_run) }}<template v-if="r.sync_note">: {{ r.sync_note }}</template></small>
                </template>
                <span v-else class="itg-muted">Không đọc API</span>
              </td>
              <td class="num"><b>{{ r.orders_24h.toLocaleString("vi-VN") }}</b></td>
              <td class="num">{{ r.orders_7d.toLocaleString("vi-VN") }}<small v-if="r.last_order_at">mới nhất {{ ago(r.last_order_at) }}</small></td>
              <td>
                <div class="itg-actions ov-actions">
                  <NuxtLink v-if="r.sync_source" :title="feature('sync_tren_web') ? 'Xem trước API đối tác (không ghi)' : 'Test API đối tác (chỉ đọc)'" :to="{ path: '/partner/projects/tools/api-test', query: { project: r.project_id } }"><Zap :size="14" /> API</NuxtLink>
                  <NuxtLink v-if="r.campaign_id" title="Thử postback (không ghi)" :to="{ path: '/partner/projects/tools/postback-test', query: { campaign: r.campaign_id } }"><Target :size="14" /> Postback</NuxtLink>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
        <p v-if="query.data.value && !shown.length" class="itg-muted" style="padding: 12px 4px">Không có dự án nào khớp.</p>
      </div>
    </section>
  </div>
</template>
<style scoped>
.itg-kpi { background: transparent; color: inherit; font: inherit; text-align: left; cursor: pointer; }
.itg-kpi[aria-pressed="true"] { border-color: var(--hub-accent, #6d4aff); box-shadow: 0 0 0 1px var(--hub-accent, #6d4aff) inset; }
.ov-search { position: relative; color: var(--hub-muted, var(--color-body-subtle)); }
.ov-search > svg { position: absolute; left: 12px; bottom: 13px; z-index: 1; pointer-events: none; }
html .ov-search input, html.hub-astra .ov-search input { width: 100%; height: 42px; padding-left: 36px !important; }
.ov-table td:first-child { min-width: 200px; }
.ov-table td:nth-child(2) { min-width: 170px; max-width: 230px; }
.ov-table td:nth-child(4) { min-width: 190px; max-width: 240px; }
.ov-name { font-weight: 600; color: inherit; text-decoration: none; }
.ov-name:hover { color: var(--hub-accent, #6d4aff); }
.ov-why { overflow-wrap: anywhere; }
.ov-actions { flex-wrap: nowrap; justify-content: flex-end; }
.ov-actions a { height: 28px; padding: 0 8px; }
.ov-table td:nth-child(4) small { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.ov-pb { white-space: nowrap; }
.ov-ok { color: #16a34a; }
.ov-bad { color: #dc2626; }
</style>
