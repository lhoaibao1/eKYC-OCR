<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { ChevronDown, ChevronRight } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import BiSkeleton from "./BiSkeleton.vue"
import BiColumns from "./BiColumns.vue"
import { useMyColumns } from "~/composables/useMyColumns"
import { api } from "~/lib/api/client"
import { full } from "~/lib/bi"

// Bảng hoa hồng (owner, 2026-11-01: "kéo luôn bảng hoa hồng bên Hub về luôn, khi bên đó sửa hay gì là đều biết và
// update"): the HUB's own figures, read live — partner rate, default member rate, every person's Khoán / Chia with
// kỳ 1 — refreshed every minute and when the tab comes back; a HUB change also arrives in Thông báo.
// Backend commission_table.go.
type Rate = { kind: "percent" | "fixed"; amount: number; first?: number | null }
type Person = { name: string; email: string; source: "khoan" | "chia"; level: string; rate: Rate; set_by: string; updated_at: string }
type Camp = { id: string; code: string; name: string; status: string; project: string; partner: string; partner_rate: Rate | null; member_rate: Rate | null; people: Person[]; updated_at: string | null }
// Theo người first (owner, 2026-11-01: "hoa hồng là cái mà t đã khoán xuống cho user và AM hay TL đã khoán, chứ không
// phải bảng giá chiến dịch"): each person of the line with the campaigns where the admin (Khoán) or their manager
// (Chia) gave them a rate, and what they really get; the campaign view stays as the second tab.
type PItem = { campaign_code: string; campaign_name: string; status: string; level: string; source: string; effective: Rate | null; manager_rate: Rate | null; set_by: string; updated_at: string }
type PRow = { id: string; name: string; email: string; code: string; role: string; manager: string; items: PItem[] }
const view = ref<"people" | "campaigns">("people")
const pq = useQuery({ queryKey: ["/api/v1/tenant/reconcile/commission-people"], queryFn: () => api<{ data: PRow[] }>("/api/v1/tenant/reconcile/commission-people"), refetchInterval: 60_000, refetchOnWindowFocus: true })
const ROLES: Record<string, string> = { hod: "HOD", am: "AM", team_lead: "TeamLead", publisher: "Publisher", dsa: "DSA", tsa: "TSA", sale_admin: "Sale admin" }
const pRole = ref(""), pOnly = ref(true)
const people = computed(() => (pq.data.value?.data ?? []).filter((p) => (!pOnly.value || p.items.length) && (!pRole.value || p.role === pRole.value) && `${p.name} ${p.code} ${p.email} ${p.manager} ${p.items.map((i) => i.campaign_code).join(" ")}`.toLocaleLowerCase("vi").includes(search.value.toLocaleLowerCase("vi"))))
const lastOf = (p: PRow) => p.items.reduce<string | null>((m, i) => (!m || i.updated_at > m ? i.updated_at : m), null)
const srcLabel = (i: PItem) => (i.source === "price" ? "Khoán (admin)" : i.source === "manager" ? `Chia${i.set_by ? " · " + i.set_by : " (quản lý)"}` : "Giá chiến dịch")
const q = useQuery({ queryKey: ["/api/v1/tenant/reconcile/commission-table"], queryFn: () => api<{ data: Camp[] }>("/api/v1/tenant/reconcile/commission-table"), refetchInterval: 60_000, refetchOnWindowFocus: true, enabled: computed(() => view.value === "campaigns") })
const search = ref(""), status = ref("active")
const list = computed(() => (q.data.value?.data ?? []).filter((c) => (!status.value || c.status === status.value) && `${c.code} ${c.name} ${c.partner} ${c.project} ${c.people.map((p) => p.name).join(" ")}`.toLocaleLowerCase("vi").includes(search.value.toLocaleLowerCase("vi"))))
const open = ref(new Set<string>())
const toggle = (id: string) => { const s = new Set(open.value); s.has(id) ? s.delete(id) : s.add(id); open.value = s }
const fmt = (r: Rate | null | undefined) => (!r ? "—" : r.kind === "percent" ? `${(r.amount / 100).toLocaleString("vi-VN")}%` : `${full(r.amount)} đ`)
const first = (r: Rate) => (r.first == null ? "—" : r.kind === "percent" ? `${(r.first / 100).toLocaleString("vi-VN")}%` : `${full(r.first)} đ`)
const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString("vi-VN", { dateStyle: "short", timeStyle: "short" }) : "—")
const STATUS: Record<string, string> = { active: "Đang chạy", paused: "Tạm dừng", ended: "Kết thúc" }
// Columns each person picks for themselves (owner, 2026-11-07: "làm tất cả các modules"); parent table and the
// table that opens under a row are chosen in one dialog (two groups).
const peopleCols = useMyColumns("ds.commission.people", [
  { key: "name", label: "Người", required: true },
  { key: "role", label: "Vai trò" },
  { key: "manager", label: "Quản lý trực tiếp" },
  { key: "items", label: "Chiến dịch được khoán", cls: "n" },
  { key: "updated", label: "Cập nhật gần nhất" },
])
const itemCols = useMyColumns("ds.commission.people.items", [
  { key: "campaign", label: "Chiến dịch", required: true },
  { key: "level", label: "Cấp" },
  { key: "effective", label: "Mức nhận", cls: "n" },
  { key: "first", label: "Kỳ 1 (tuần)", cls: "n" },
  { key: "source", label: "Khoán bởi" },
  { key: "manager_rate", label: "Mức của quản lý", cls: "n" },
  { key: "updated", label: "Cập nhật" },
])
const campCols = useMyColumns("ds.commission.campaigns", [
  { key: "campaign", label: "Chiến dịch", required: true },
  { key: "partner", label: "Đối tác / Dự án" },
  { key: "partner_rate", label: "Đối tác trả", cls: "n" },
  { key: "member_rate", label: "Mặc định thành viên", cls: "n" },
  { key: "own", label: "Mức riêng", cls: "n" },
  { key: "updated", label: "Cập nhật gần nhất" },
])
const campPeopleCols = useMyColumns("ds.commission.campaigns.people", [
  { key: "name", label: "Người", required: true },
  { key: "source", label: "Đặt ở" },
  { key: "level", label: "Cấp" },
  { key: "rate", label: "Mức", cls: "n" },
  { key: "first", label: "Kỳ 1 (tuần)", cls: "n" },
  { key: "updated", label: "Cập nhật" },
])
</script>

<template>
  <div class="bi-page">
    <section class="v v-full">
      <header class="v-h">
        <div><h4>Bảng hoa hồng · lấy trực tiếp từ HUB</h4><p class="bi-muted">Mức hoa hồng từng người được khoán: admin khoán (Khoán hoa hồng) và AM / TeamLead chia xuống cấp dưới (Chia hoa hồng), kèm kỳ 1, ai đặt, lúc nào. HUB sửa là bảng tự cập nhật và có Thông báo.<template v-if="pq.dataUpdatedAt.value"> Lấy lúc {{ new Date(pq.dataUpdatedAt.value).toLocaleTimeString("vi-VN") }}.</template></p></div>
        <div class="frm-inline">
          <input v-model="search" type="search" class="ct-search" placeholder="Tìm người, mã, chiến dịch" aria-label="Tìm" />
          <BiSelect v-if="view === 'people'" v-model="pRole" label="Vai trò" clearable placeholder="Mọi vai trò" :options="Object.entries(ROLES).map(([value, label]) => ({ value, label }))" />
          <label v-if="view === 'people'" class="ct-only"><input v-model="pOnly" type="checkbox" /> Chỉ người đã được khoán</label>
          <BiSelect v-if="view === 'campaigns'" v-model="status" label="Trạng thái" clearable placeholder="Mọi trạng thái" :options="[{ value: 'active', label: 'Đang chạy' }, { value: 'paused', label: 'Tạm dừng' }]" />
          <BiColumns v-if="view === 'people'" :groups="[{ title: 'Bảng người', cols: peopleCols }, { title: 'Chiến dịch của người (mở dưới dòng)', cols: itemCols }]" />
          <BiColumns v-else :groups="[{ title: 'Bảng chiến dịch', cols: campCols }, { title: 'Người có mức riêng (mở dưới dòng)', cols: campPeopleCols }]" />
        </div>
      </header>
      <nav class="bi-document-tabs"><button type="button" :class="{ 'is-on': view === 'people' }" @click="view = 'people'">Theo người</button><button type="button" :class="{ 'is-on': view === 'campaigns' }" @click="view = 'campaigns'">Theo chiến dịch</button></nav>
      <template v-if="view === 'people'">
      <BiSkeleton v-if="pq.isPending.value" kind="table" />
      <p v-else-if="pq.isError.value" class="bi-notice is-error" role="alert">{{ (pq.error.value as Error).message }}</p>
      <div v-else class="v-scroll v-scroll--tall">
        <table class="v-table v-table--sticky">
          <thead><tr><th v-for="c in peopleCols.shown" :key="c.key" :class="c.cls">{{ c.label }}</th></tr></thead>
          <tbody>
            <template v-for="p in people" :key="p.id">
              <tr class="row-click" @click="toggle(p.id)">
                <template v-for="c in peopleCols.shown" :key="c.key">
                  <td v-if="c.key === 'name'"><component :is="open.has(p.id) ? ChevronDown : ChevronRight" :size="14" class="ct-chev" /><b>{{ p.name }}</b> <small class="bi-muted">{{ p.code }}</small></td>
                  <td v-else-if="c.key === 'role'">{{ ROLES[p.role] || p.role }}</td>
                  <td v-else-if="c.key === 'manager'">{{ p.manager || "—" }}</td>
                  <td v-else-if="c.key === 'items'" class="n">{{ p.items.length || "—" }}</td>
                  <td v-else-if="c.key === 'updated'">{{ when(lastOf(p)) }}</td>
                </template>
              </tr>
              <tr v-if="open.has(p.id)" class="ct-sub"><td :colspan="peopleCols.colspan()">
                <p v-if="!p.items.length" class="bi-muted">Chưa được khoán riêng: nhận mức mặc định của chiến dịch.</p>
                <table v-else class="v-table"><thead><tr><th v-for="c in itemCols.shown" :key="c.key" :class="c.cls">{{ c.label }}</th></tr></thead>
                  <tbody><tr v-for="(i, k) in p.items" :key="k"><template v-for="c in itemCols.shown" :key="c.key">
                    <td v-if="c.key === 'campaign'"><b>{{ i.campaign_code }}</b> <small class="bi-muted">{{ i.campaign_name }}</small></td>
                    <td v-else-if="c.key === 'level'">{{ i.level || "—" }}</td>
                    <td v-else-if="c.key === 'effective'" class="n"><b>{{ fmt(i.effective) }}</b></td>
                    <td v-else-if="c.key === 'first'" class="n">{{ i.effective ? first(i.effective) : "—" }}</td>
                    <td v-else-if="c.key === 'source'">{{ srcLabel(i) }}</td>
                    <td v-else-if="c.key === 'manager_rate'" class="n">{{ fmt(i.manager_rate) }}</td>
                    <td v-else-if="c.key === 'updated'">{{ when(i.updated_at) }}</td>
                  </template></tr></tbody>
                </table>
              </td></tr>
            </template>
            <tr v-if="!people.length"><td :colspan="peopleCols.colspan()" class="v-empty">Không có người khớp bộ lọc.</td></tr>
          </tbody>
        </table>
      </div>
      </template>
      <template v-else>
      <BiSkeleton v-if="q.isPending.value" kind="table" />
      <p v-else-if="q.isError.value" class="bi-notice is-error" role="alert">{{ (q.error.value as Error).message }}</p>
      <div v-else class="v-scroll v-scroll--tall">
        <table class="v-table v-table--sticky">
          <thead><tr><th v-for="k in campCols.shown" :key="k.key" :class="k.cls">{{ k.label }}</th></tr></thead>
          <tbody>
            <template v-for="c in list" :key="c.id">
              <tr class="row-click" @click="toggle(c.id)">
                <template v-for="k in campCols.shown" :key="k.key">
                  <td v-if="k.key === 'campaign'"><component :is="open.has(c.id) ? ChevronDown : ChevronRight" :size="14" class="ct-chev" /><b>{{ c.code }}</b> <small class="bi-muted">{{ c.name }}</small><span v-if="c.status !== 'active'" class="ct-st">{{ STATUS[c.status] || c.status }}</span></td>
                  <td v-else-if="k.key === 'partner'">{{ c.partner || "—" }} <small class="bi-muted">{{ c.project }}</small></td>
                  <td v-else-if="k.key === 'partner_rate'" class="n"><b>{{ fmt(c.partner_rate) }}</b></td>
                  <td v-else-if="k.key === 'member_rate'" class="n">{{ fmt(c.member_rate) }}</td>
                  <td v-else-if="k.key === 'own'" class="n">{{ c.people.length ? `${c.people.length} người` : "—" }}</td>
                  <td v-else-if="k.key === 'updated'">{{ when(c.updated_at) }}</td>
                </template>
              </tr>
              <tr v-if="open.has(c.id)" class="ct-sub"><td :colspan="campCols.colspan()">
                <p v-if="!c.people.length" class="bi-muted">Chưa ai có mức riêng: mọi người nhận mức mặc định {{ fmt(c.member_rate) }}.</p>
                <table v-else class="v-table"><thead><tr><th v-for="k in campPeopleCols.shown" :key="k.key" :class="k.cls">{{ k.label }}</th></tr></thead>
                  <tbody><tr v-for="(p, i) in c.people" :key="i"><template v-for="k in campPeopleCols.shown" :key="k.key">
                    <td v-if="k.key === 'name'">{{ p.name }} <small class="bi-muted">{{ p.email }}</small></td>
                    <td v-else-if="k.key === 'source'">{{ p.source === "khoan" ? "Khoán hoa hồng (admin)" : `Chia hoa hồng${p.set_by ? " · " + p.set_by : ""}` }}</td>
                    <td v-else-if="k.key === 'level'">{{ p.level || "—" }}</td>
                    <td v-else-if="k.key === 'rate'" class="n"><b>{{ fmt(p.rate) }}</b></td>
                    <td v-else-if="k.key === 'first'" class="n">{{ first(p.rate) }}</td>
                    <td v-else-if="k.key === 'updated'">{{ when(p.updated_at) }}</td>
                  </template></tr></tbody>
                </table>
              </td></tr>
            </template>
            <tr v-if="!list.length"><td :colspan="campCols.colspan()" class="v-empty">Không có chiến dịch khớp bộ lọc.</td></tr>
          </tbody>
        </table>
      </div>
      </template>
    </section>
  </div>
</template>

<style scoped>
.ct-search { width: 240px; height: 32px; padding: 0 10px; border: 1px solid #8a8886; border-radius: 2px; }
.ct-only { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: #605e5c; }
.ct-chev { display: inline-block !important; vertical-align: middle; margin-right: 4px; color: #605e5c; }
.ct-st { margin-left: 6px; padding: 0 6px; border-radius: 2px; background: #F3F2F1; color: #605E5C; font-size: 11px; }
.ct-sub > td { background: #FAF9F8; padding: 8px 12px 12px 30px !important; }
</style>
