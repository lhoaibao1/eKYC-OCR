<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Search } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { formatMinor } from "~/lib/format/money"
import { coverColors, initials, statusTone, toneVar } from "~/lib/mx"

// Lead on a phone (concept L4, 2026-10-09): the internal leads (Lotte DS, SFinance TSA) as cards — customer, code,
// loan, term, type, province, the member and link it came through — with a project switch and status chips. Tapping a card the person may
// process opens Xử lý lead; anyone else sees the lead without the controls.
const emit = defineEmits<{ process: [row: Record<string, unknown>] }>()
type Row = Record<string, unknown>
const q = useQuery({ queryKey: ["/api/v1/leads"], queryFn: () => api<{ data: Row[] }>("/api/v1/leads") })
const orderStatuses = useOrderStatuses()
const names = useNetworkNames()
const rows = computed(() => q.data.value?.data ?? [])
const prefixes = computed(() => [...new Set(rows.value.map((r) => String(r.prefix || "")).filter(Boolean))].sort())
const projectLabel: Record<string, string> = { LF: "Lotte DS", SF: "SFinance TSA" }
const proj = ref("")
const status = ref("")
const needle = ref("")
const statusChips = computed(() => [{ value: "", label: "Tất cả" }, ...orderStatuses.filterOptions.value])
const list = computed(() => {
  const n = needle.value.trim().toLocaleLowerCase("vi")
  return rows.value.filter((r) =>
    (!proj.value || r.prefix === proj.value) &&
    (!status.value || String(r.status_key ?? r.status) === status.value) &&
    (!n || [r.customer_name, r.lead_code, r.customer_phone, r.id_number].some((v) => String(v ?? "").toLocaleLowerCase("vi").includes(n))))
})
// Owner, 2026-10-24: the lead shows its campaign's own picture; search and filters stay on screen; paged.
type Camp = { id: string; offer?: { thumb_url?: string; banner_url?: string } }
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Camp[] }>("/api/v1/campaigns") })
const logos = computed(() => new Map((campaigns.data.value?.data ?? []).map((c) => [c.id, String(c.offer?.thumb_url || c.offer?.banner_url || "")])))
const pager = usePager(list, 20)
watch([proj, status, needle], () => pager.reset())
const when = (v: unknown) => {
  const d = new Date(String(v ?? ""))
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleString("vi-VN", { hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit" })
}
</script>

<template>
  <div class="mx-page mld">
    <MxHero title="Lead" sub="Khách để lại thông tin qua landing Lotte DS, SFinance TSA" :back="false" />
    <div class="au-bar mx-stick">
      <div class="au-tools"><label class="au-search"><Search :size="18" /><input v-model="needle" type="text" inputmode="search" enterkeyhint="search" autocomplete="off" autocorrect="off" spellcheck="false" placeholder="Tên, SĐT, CCCD, mã lead" aria-label="Tìm lead" /></label></div>
      <div v-if="prefixes.length > 1" class="au-chips" role="group" aria-label="Dự án">
        <button type="button" class="au-chip" :aria-pressed="proj === ''" @click="proj = ''">Mọi dự án</button>
        <button v-for="p in prefixes" :key="p" type="button" class="au-chip" :aria-pressed="proj === p" @click="proj = p">{{ projectLabel[p] ?? p }}</button>
      </div>
      <div class="au-chips" role="group" aria-label="Trạng thái">
        <button v-for="s in statusChips" :key="s.value" type="button" class="au-chip" :aria-pressed="status === s.value" @click="status = s.value">{{ s.label }}</button>
      </div>
    </div>
    <div class="mx-body">
      <button v-for="(r, i) in pager.rows" :key="String(r.id)" type="button" class="mld__card au-in" :style="{ animationDelay: `${Math.min(i, 10) * 30}ms` }" @click="emit('process', r)">
        <span class="mld__top">
          <span v-if="logos.get(String(r.campaign_id))" class="mld__logo mld__logo--img"><img :src="logos.get(String(r.campaign_id))" alt="" loading="lazy" /></span>
          <span v-else class="mld__logo" :style="{ background: `linear-gradient(140deg, ${coverColors(String(names.campaign(r.campaign_id)))[0]}, ${coverColors(String(names.campaign(r.campaign_id)))[1]})` }">{{ r.prefix || initials(String(names.campaign(r.campaign_id))) }}</span>
          <span class="mld__who"><b>{{ r.customer_name || "—" }}</b><small>{{ projectLabel[String(r.prefix)] ?? names.campaign(r.campaign_id) }} · {{ r.lead_code || r.external_order_id }}</small></span>
          <span class="mx-pill" :style="toneVar(statusTone(String(r.status)))">{{ orderStatuses.label(r.biz_status) || r.status }}</span>
        </span>
        <span class="mld__money">
          <span><small>Số tiền vay</small><b>{{ formatMinor(r.loan_amount) }}</b></span>
          <span><small>Thời hạn</small><b>{{ r.loan_term ? `${r.loan_term} tháng` : "—" }}</b></span>
        </span>
        <span class="mld__foot">
          <span v-if="r.customer_type_label" class="mx-tag">{{ String(r.customer_type_label).replace("Khách hàng ", "") }}</span>
          <span v-if="r.province" class="mx-tag">{{ r.province }}</span>
          <small>{{ [r.member_name, when(r.created_at)].filter(Boolean).join(" · ") }}</small>
        </span>
        <span v-if="r.assignee_name" class="mld__assign">Phân công: {{ r.assignee_name }}</span>
      </button>
      <AuPager :pager="pager" />
      <p v-if="q.data.value && !list.length" class="mld__none">{{ rows.length ? "Không có lead nào khớp." : "Chưa có lead nào." }}</p>
    </div>
  </div>
</template>

<style scoped>
.mld__logo--img { overflow: hidden; background: #fff; }
.mld__logo--img img { width: 100%; height: 100%; object-fit: cover; }
.mld__card { display: flex; flex-direction: column; gap: 10px; padding: 14px; border: 0; border-radius: 22px; background: var(--mx-card); box-shadow: var(--mx-shadow); text-align: left; font: inherit; color: var(--mx-text); cursor: pointer; }
.mld__top { display: flex; gap: 12px; align-items: center; }
.mld__logo { width: 44px; height: 44px; border-radius: 14px; color: #fff; display: grid; place-items: center; font-weight: 900; font-size: 14px; flex-shrink: 0; }
.mld__who { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.mld__who b { font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mld__who small { font-size: 12px; color: var(--mx-muted); }
.mld__money { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; padding: 10px 12px; border-radius: 14px; background: color-mix(in srgb, var(--mx-muted) 7%, transparent); }
.mld__money span { display: flex; flex-direction: column; gap: 2px; }
.mld__money small { font-size: 11px; color: var(--mx-muted); }
.mld__money b { font-size: 14px; }
.mld__foot { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.mld__foot small { margin-left: auto; font-size: 11.5px; color: var(--mx-muted); }
.mld__assign { font-size: 12px; font-weight: 700; color: var(--mx-violet); }
.mld__none { margin: 8px 0; font-size: 13.5px; color: var(--mx-muted); text-align: center; }
</style>
