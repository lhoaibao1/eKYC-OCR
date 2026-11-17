<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Search } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import BiCaseRecord from "./BiCaseRecord.vue"
import { api } from "~/lib/api/client"
import { full } from "~/lib/bi"
import { useOrderStatuses } from "~/composables/useOrderStatuses"
import { STATUS_OPTS, lineText, when, type Conv, type LeadCol } from "./caseFields"

// Tìm kiếm, kiểu Core banking (owner, 2026-11-14: "Tìm mã gì cũng được, tìm đúng mã thì mới hiện ra thông tin rồi bấm
// chi tiết như hệ thống quản lý Loan của ngân hàng"; "đâu phải popup" → chọn "Kiểu Core banking"): a lookup panel
// (Tìm theo + mã), nothing listed before a search, results as a compact table; a row opens the case record as its
// own page (BiCaseRecord), edited there. All of it lives in the URL: ?ma=&theo=&ho_so=.
type Res = { items: Conv[]; more: boolean; fields: LeadCol[]; can_edit: boolean }
const route = useRoute(), router = useRouter()
const BY = [{ value: "all", label: "Mã bất kỳ" }, { value: "order", label: "Mã đơn / mã case" }, { value: "phone", label: "Số điện thoại" }, { value: "id_number", label: "CCCD / CMND" }, { value: "staff", label: "Mã nhân viên" }]
const typed = ref(String(route.query.ma ?? "")), by = ref(String(route.query.theo ?? "all"))
const code = computed(() => String(route.query.ma ?? "").trim())
const theo = computed(() => String(route.query.theo ?? ""))
const recordId = computed(() => String(route.query.ho_so ?? ""))
const set = (q: Record<string, string | undefined>) => router.replace({ query: { ...route.query, ...q } })
function run() { set({ ma: typed.value.trim() || undefined, theo: by.value === "all" ? undefined : by.value, ho_so: undefined }) }

const search = (q: string, b = "") => api<{ data: Res }>(`/api/v1/tenant/reconcile/search?q=${encodeURIComponent(q)}${b ? `&by=${b}` : ""}`)
const res = useQuery({ queryKey: computed(() => ["/api/v1/tenant/reconcile/search", code.value, theo.value]), queryFn: () => search(code.value, theo.value), enabled: computed(() => code.value.length >= 3), retry: false })
const out = computed(() => (code.value.length >= 3 ? res.data.value?.data : undefined))
// The record loads by its case id, so it stays open when its order code is edited.
const rec = useQuery({ queryKey: computed(() => ["/api/v1/tenant/reconcile/search", recordId.value, "order"]), queryFn: () => search(recordId.value, "order"), enabled: computed(() => !!recordId.value), retry: false })
const record = computed(() => rec.data.value?.data.items.find((c) => c.id === recordId.value) ?? null)

const statuses = useOrderStatuses()
const statusName = (c: Conv) => statuses.label(c.biz_status) || STATUS_OPTS.find((o) => o.value === c.status)?.label || c.status
const statusTone = (c: Conv) => ({ approved: "ok", paid: "ok", rejected: "bad", cancelled: "bad" } as Record<string, string>)[c.status] ?? "warn"
</script>

<template>
  <div class="bi-page">
    <BiCaseRecord v-if="recordId && record" :conv="record" :cols="rec.data.value?.data.fields ?? []" :can-edit="!!rec.data.value?.data.can_edit" @back="set({ ho_so: undefined })" />
    <section v-else-if="recordId && rec.isError.value" class="v v-full"><p class="bi-notice is-error" role="alert">{{ (rec.error.value as Error).message }}</p></section>
    <section v-else-if="recordId && rec.data.value" class="v v-full"><p class="sr__empty">Không tìm thấy case này. <button type="button" class="ghost-btn" @click="set({ ho_so: undefined })">Quay lại</button></p></section>

    <template v-else-if="!recordId">
      <section class="sr__panel">
        <h5>Tra cứu hồ sơ case</h5>
        <form class="sr__form" role="search" @submit.prevent="run">
          <label class="sr__by"><span>Tìm theo</span><BiSelect v-model="by" label="Tìm theo" :options="BY" /></label>
          <label class="sr__code"><span>Mã cần tìm</span>
            <span class="sr__box"><Search :size="16" /><input v-model="typed" autofocus maxlength="120" placeholder="Nhập đúng mã rồi bấm Tìm" aria-label="Mã cần tìm" /></span>
          </label>
          <button type="submit" class="pay-btn" :disabled="typed.trim().length < 3">Tìm</button>
          <button v-if="code" type="button" class="ghost-btn" @click="typed = ''; by = 'all'; set({ ma: undefined, theo: undefined })">Xóa</button>
        </form>
        <p class="sr__hint">Chỉ hiện case khớp nguyên mã. "Mã bất kỳ" tìm trong mã đơn, mã case, số điện thoại (0… hoặc 84…), CCCD, mã nhân viên, click id và mọi mã đối tác gửi kèm.</p>
      </section>

      <section class="sr__panel">
        <h5>Kết quả<template v-if="out && out.items.length"> · {{ out.items.length }}{{ out.more ? "+" : "" }} case</template></h5>
        <p v-if="res.isError.value && code" class="bi-notice is-error sr__pad" role="alert">{{ (res.error.value as Error).message }}</p>
        <p v-else-if="!code" class="sr__empty">Chưa tra cứu.</p>
        <p v-else-if="out && !out.items.length" class="sr__empty">Không có case nào khớp đúng mã <b>{{ code }}</b>.</p>
        <div v-else-if="out" class="sr__scroll">
          <table class="sr__table">
            <thead><tr><th>Mã đơn</th><th>Khách hàng</th><th>Số điện thoại</th><th>CCCD</th><th>Chiến dịch</th><th>Mức</th><th>Sale</th><th>Quản lý</th><th>Trạng thái</th><th class="n">Giải ngân</th><th class="n">Hoa hồng phải chi</th><th>Ngày tạo</th><th>Ngày giải ngân</th></tr></thead>
            <tbody>
              <tr v-for="c in out.items" :key="c.id" tabindex="0" @click="set({ ho_so: c.id })" @keydown.enter="set({ ho_so: c.id })">
                <td class="is-code"><a>{{ c.order || c.id.slice(0, 8) }}</a></td>
                <td>{{ c.lead.customer_name || "—" }}</td>
                <td>{{ c.lead.customer_phone || "—" }}</td>
                <td>{{ c.lead.id_number || "—" }}</td>
                <td>{{ c.campaign_code }}</td>
                <td>{{ c.level || "—" }}</td>
                <td>{{ c.sale_name ? (c.sale_code ? `${c.sale_name} · ${c.sale_code}` : c.sale_name) : "Chưa gán" }}</td>
                <td class="is-line">{{ lineText(c.line) }}</td>
                <td><span class="sr__chip" :class="`is-${statusTone(c)}`">{{ statusName(c) }}</span></td>
                <td class="n">{{ full(c.sale_amount) }}</td>
                <td class="n">{{ full(c.publisher_commission) }}</td>
                <td>{{ when(c.created_at) }}</td>
                <td>{{ when(c.approved_at) }}</td>
              </tr>
            </tbody>
          </table>
          <p v-if="out.more" class="sr__hint sr__pad">Chỉ hiện 100 case mới nhất — chọn "Tìm theo" cụ thể hơn để thu hẹp.</p>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.sr__panel { min-width: 0; background: #fff; border: 1px solid #E1DFDD; margin-bottom: 12px; font-size: 13px; color: #252423; }
.sr__panel > h5 { margin: 0; padding: 8px 16px; background: #F3F2F1; border-bottom: 1px solid #E1DFDD; font-size: 12px; font-weight: 600; letter-spacing: .4px; text-transform: uppercase; color: #323130; }
.sr__form { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 10px 12px; padding: 14px 16px 4px; }
.sr__form label { display: grid; gap: 4px; }
.sr__form label > span:first-child { font-size: 12px; color: #605E5C; }
.sr__by { width: 200px; }
.sr__code { flex: 1; min-width: 240px; max-width: 520px; }
.sr__box { display: flex; align-items: center; gap: 8px; height: 32px; padding: 0 10px; border: 1px solid #8A8886; border-radius: 2px; background: #fff; color: #605E5C; }
.sr__box:focus-within { border-color: #118DFF; box-shadow: 0 0 0 1px #118DFF; }
.sr__box input { flex: 1; min-width: 0; height: 100%; border: 0 !important; outline: 0; background: transparent; font: 14px ui-monospace, Consolas, monospace; color: #252423; box-shadow: none !important; }
.sr__hint { margin: 6px 16px 12px; font-size: 12px; color: #605E5C; }
.sr__pad { margin: 10px 16px; }
.sr__empty { margin: 0; padding: 16px; color: #8A8886; }
.sr__scroll { overflow-x: auto; }
.sr__table { width: 100%; border-collapse: collapse; }
.sr__table th, .sr__table td { padding: 8px 12px !important; border: 0 !important; border-bottom: 1px solid #EDEBE9 !important; text-align: left; white-space: nowrap; height: auto !important; }
.sr__table th { background: #FAF9F8 !important; color: #605E5C !important; font-size: 12px; font-weight: 600; }
.sr__table td.is-line { white-space: normal; min-width: 160px; max-width: 220px; }
.sr__table .n { text-align: right; font-variant-numeric: tabular-nums; }
.sr__table tbody tr { cursor: pointer; }
.sr__table tbody tr:hover, .sr__table tbody tr:focus-visible { background: #EFF6FC; outline: 0; }
.sr__table a { color: #005A9E; font-weight: 600; text-decoration: underline; }
.is-code { font-family: ui-monospace, Consolas, monospace; font-size: 12px; }
.sr__chip { padding: 2px 8px; border-radius: 3px; font-size: 12px; font-weight: 600; background: #FFF4CE; color: #8A5300; }
.sr__chip.is-ok { background: #DFF6DD; color: #107C10; }
.sr__chip.is-bad { background: #FDE7E9; color: #A4262C; }
@media (max-width: 640px) { .sr__by, .sr__code { width: 100%; max-width: none; } }
</style>
