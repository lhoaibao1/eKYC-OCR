<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Pause, Pencil, Play, Trash2 } from "lucide-vue-next"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { api } from "~/lib/api/client"
import { offerPayout } from "~/lib/affiliate/offer"
import { parseLink, sampleLink } from "~/lib/affiliate/partnerLink"
import CampaignSetupDialog from "~/components/campaign/CampaignSetupDialog.vue"
import PostbackSetupCard from "~/components/campaign/PostbackSetupCard.vue"
import ProjectConfigCard from "~/components/campaign/ProjectConfigCard.vue"
import BillingCard from "~/components/campaign/BillingCard.vue"
import StatusMapCard from "~/components/campaign/StatusMapCard.vue"

// Cấu hình của một chiến dịch, trong trang chiến dịch (owner, 2026-10-27: "Gộp … theo thông tin Chiến dịch vì hoa
// hồng theo nhiều kiểu khác nhau"): what was the Dự án page — settings and partner link, postback, statuses,
// revenue & billing, the project's config file. Every project has one campaign, so the campaign is the one page.
const props = defineProps<{ campaign: Record<string, unknown>; tab: string }>()
const emit = defineEmits<{ changed: [] }>()
const { can } = useAccess()
const client = useQueryClient()
const c = computed(() => props.campaign)
const projectId = computed(() => String(c.value.project_id ?? ""))
const link = computed(() => parseLink(String(c.value.destination_url ?? "")))
const { locked } = useAdminCatalog()
const manage = computed(() => can("campaigns.manage") && !locked.value)
const editOpen = ref(false)
const busy = ref(false)
// Off = paused: links stop sending traffic and postbacks are refused; everything recorded stays.
async function toggle() {
  const next = c.value.status === "active" ? "paused" : "active"
  if (next === "paused" && !(await askConfirm({ kind: "warning", title: "Tắt chiến dịch? Link của Publisher ngừng chạy và đơn mới đối tác báo về bị từ chối cho tới khi bật lại. Đơn đã có vẫn được cập nhật trạng thái.", ok: "Tắt chiến dịch" }))) return
  busy.value = true
  try {
    await api(`/api/v1/campaigns/${c.value.id}/status`, { method: "POST", body: { status: next } })
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    emit("changed")
    toast({ tone: "success", title: next === "paused" ? "Đã tắt chiến dịch" : "Đã bật lại chiến dịch" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đổi được trạng thái") })
  } finally {
    busy.value = false
  }
}
async function remove() {
  if (!(await askConfirm({ kind: "delete", title: `Xóa chiến dịch “${c.value.name}”? Không hoàn tác được. Chiến dịch đã có click hoặc đơn thì không xóa được — hãy tắt.` }))) return
  busy.value = true
  try {
    await api(`/api/v1/projects/${projectId.value}`, { method: "DELETE" })
    await client.invalidateQueries({ queryKey: ["/api/v1/projects"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    toast({ tone: "success", title: "Đã xóa chiến dịch" })
    await navigateTo("/campaigns")
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  } finally {
    busy.value = false
  }
}
// Which report this campaign's leads feed (owner, 2026-10-02): the orders report, or Lead FE Credit (FE Credit).
const reportQuery = useQuery({
  queryKey: computed(() => ["/api/v1/projects", projectId.value, "report"]),
  enabled: computed(() => Boolean(projectId.value)),
  queryFn: () => api<{ data: { report: string; file?: string } }>(`/api/v1/projects/${projectId.value}/report`),
})
const reportOptions = [{ value: "orders", label: "Báo cáo Đơn hàng / Lead" }, { value: "deeplink", label: "Báo cáo Lead FE Credit (tách riêng)" }]
async function setReport(v: string) {
  try {
    await api(`/api/v1/projects/${projectId.value}/report`, { method: "PUT", body: { report: v } })
    await reportQuery.refetch()
    await client.invalidateQueries({ queryKey: ["/api/v1/conversions"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/leads"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/deeplink-leads"] })
    toast({ tone: "success", title: v === "deeplink" ? "Lead chiến dịch này giờ ở Báo cáo → Lead FE Credit" : "Lead chiến dịch này giờ ở Báo cáo Đơn hàng / Lead" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  }
}
type TableRow = { label: string; kind: string; rate_bps?: number; amount_minor?: number }
const table = computed(() => ((c.value.offer as { commission_rates?: TableRow[] } | undefined)?.commission_rates ?? []))
const pct = new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 2 })
const eligibility = (v: unknown) => (v === "open" ? "Tự do — đăng ký là chạy" : "Cần duyệt từng Publisher")
</script>
<template>
  <div class="cmg">
    <AdminManagedNote v-if="locked" what="Cấu hình chiến dịch, postback, trạng thái và đối soát" />
    <section v-if="tab === 'settings'" class="nova-card cmg__card">
      <header class="cmg__head">
        <h2>Cài đặt chiến dịch</h2>
        <div v-if="manage" class="cmg__acts">
          <button type="button" class="cmg__btn" :class="c.status === 'active' ? 'cmg__btn--warn' : 'cmg__btn--ok'" :disabled="busy" @click="toggle">
            <Pause v-if="c.status === 'active'" :size="14" /><Play v-else :size="14" /> {{ c.status === "active" ? "Tắt chiến dịch" : "Bật lại" }}
          </button>
          <button v-if="can('projects.manage')" type="button" class="cmg__btn cmg__btn--danger" :disabled="busy" @click="remove"><Trash2 :size="14" /> Xóa</button>
          <CampaignSetupDialog v-model:open="editOpen" :campaign="c" @saved="emit('changed')">
            <template #trigger><button type="button" class="cmg__btn cmg__btn--main"><Pencil :size="14" /> Sửa</button></template>
          </CampaignSetupDialog>
        </div>
      </header>
      <div class="cmg__report">
        <span>Lead của chiến dịch hiện ở</span>
        <b v-if="reportQuery.data.value?.data.file">{{ reportOptions.find((o) => o.value === reportQuery.data.value?.data.report)?.label }}</b>
        <Select v-else :model-value="reportQuery.data.value?.data.report ?? 'orders'" :options="reportOptions" placeholder="" :disabled="!manage" @update:model-value="setReport(String($event))" />
        <small v-if="reportQuery.data.value?.data.file" class="cmg__muted">theo file cấu hình</small>
      </div>
      <dl class="cmg__dl">
        <div><dt>Tên chiến dịch</dt><dd>{{ c.name }}</dd></div>
        <div><dt>Mã chiến dịch</dt><dd><code class="cmg__code">{{ c.slug }}</code></dd></div>
        <div><dt>Publisher tham gia</dt><dd>{{ eligibility(c.eligibility) }}</dd></div>
        <div><dt>Publisher nhận <small>(Bảng hoa hồng; giá riêng ở Khoán hoa hồng)</small></dt><dd>
          <template v-if="table.length"><span v-for="r in table" :key="r.label" class="cmg__chip">{{ r.label || "Tất cả" }}: <b>{{ r.kind === "percent" ? `${pct.format((r.rate_bps ?? 0) / 100)} %` : `${pct.format(r.amount_minor ?? 0)} đ` }}</b></span></template>
          <template v-else>{{ offerPayout(c.commission) }} <small class="cmg__muted">— chưa có Bảng hoa hồng</small></template>
        </dd></div>
        <div><dt>Đối tác trả mình</dt><dd>{{ offerPayout({ publisher: (c.commission as { advertiser?: unknown })?.advertiser }) }}</dd></div>
        <div class="cmg__wide"><dt>Link đối tác</dt><dd><code>{{ link.partner || "—" }}</code></dd></div>
        <div class="cmg__wide"><dt>Tham số gắn thêm</dt><dd>
          <span v-for="p in link.params" :key="p.name" class="cmg__chip"><code>{{ p.name }}</code> = {{ p.value }}</span>
          <span v-if="link.utm" class="cmg__chip">UTM của từng link</span>
          <span v-if="!link.params.length && !link.utm">—</span>
        </dd></div>
        <div class="cmg__wide"><dt>Ví dụ link đối tác nhận</dt><dd><code>{{ c.destination_url ? sampleLink(String(c.destination_url)) : "—" }}</code></dd></div>
      </dl>
    </section>
    <PostbackSetupCard v-else-if="tab === 'postback'" :project-id="projectId" :campaign="c" />
    <BillingCard v-else-if="tab === 'billing'" :project-id="projectId" />
    <StatusMapCard v-else-if="tab === 'statuses'" :project-id="projectId" />
    <ProjectConfigCard v-else :key="projectId" :project-id="projectId" />
  </div>
</template>
<style scoped>
.cmg { display: grid; gap: 16px; }
.cmg :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.cmg__card { display: grid; gap: 14px; }
.cmg__head { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.cmg__head h2 { margin: 0; font-size: 1.08rem; font-weight: 600; color: inherit; }
.cmg__acts { display: flex; gap: 8px; flex-wrap: wrap; }
.cmg__btn { display: inline-flex; align-items: center; gap: 6px; padding: 7px 14px; border: 1px solid var(--color-border-default, var(--hub-line, #e4e4e7)); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .86rem; cursor: pointer; }
.cmg__btn:disabled { opacity: .5; cursor: default; }
.cmg__btn--main { background: var(--hub-accent, #6d4aff); border-color: transparent; color: #fff !important; }
.cmg__btn--warn { color: #b45309; border-color: rgba(180, 83, 9, .35); }
.cmg__btn--ok { color: #15803d; border-color: rgba(21, 128, 61, .35); }
.cmg__btn--danger { color: #dc2626; border-color: rgba(220, 38, 38, .35); }
.cmg__report { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding: 10px 14px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent); font-size: .9rem; }
.cmg__report > :last-child { min-width: 300px; }
.cmg__dl { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px 24px; margin: 0; }
.cmg__dl dt { font-size: .78rem; text-transform: uppercase; letter-spacing: .03em; color: var(--hub-muted, var(--color-body-subtle)); }
.cmg__dl dt small { text-transform: none; letter-spacing: 0; }
.cmg__dl dd { margin: 4px 0 0; font-size: .95rem; }
.cmg__dl code { font-size: .82rem; word-break: break-all; }
.cmg__wide { grid-column: 1 / -1; }
.cmg__muted { color: var(--hub-muted, var(--color-body-subtle)); font-size: .82rem; }
.cmg__code { display: inline-block; padding: 2px 10px; border-radius: 8px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .8em; font-weight: 600; }
.cmg__chip { display: inline-flex; gap: 4px; align-items: center; margin: 0 6px 4px 0; padding: 3px 10px; border-radius: 999px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); font-size: .84rem; }
@media (max-width: 767px) {
  .cmg__dl { grid-template-columns: minmax(0, 1fr); }
  .cmg__report { flex-direction: column; align-items: stretch; border-radius: 16px; }
  .cmg__report > :last-child { min-width: 0; }
  .cmg__dl > div { padding-bottom: 10px; border-bottom: 1px solid var(--mx-line, var(--hub-line, #e4e4e7)); }
  .cmg__dl dt { text-transform: none; letter-spacing: 0; font-size: 12px; }
}
</style>
