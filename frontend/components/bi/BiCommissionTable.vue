<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { ChevronDown, ChevronRight } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import BiSkeleton from "./BiSkeleton.vue"
import { api } from "~/lib/api/client"
import { full } from "~/lib/bi"

// Bảng hoa hồng (owner, 2026-11-01: "kéo luôn bảng hoa hồng bên Hub về luôn, khi bên đó sửa hay gì là đều biết và
// update"): the HUB's own figures, read live — partner rate, default member rate, every person's Khoán / Chia with
// kỳ 1 — refreshed every minute and when the tab comes back; a HUB change also arrives in Thông báo.
// Backend commission_table.go.
type Rate = { kind: "percent" | "fixed"; amount: number; first?: number | null }
type Person = { name: string; email: string; source: "khoan" | "chia"; level: string; rate: Rate; set_by: string; updated_at: string }
type Camp = { id: string; code: string; name: string; status: string; project: string; partner: string; partner_rate: Rate | null; member_rate: Rate | null; people: Person[]; updated_at: string | null }
const q = useQuery({ queryKey: ["/api/v1/tenant/reconcile/commission-table"], queryFn: () => api<{ data: Camp[] }>("/api/v1/tenant/reconcile/commission-table"), refetchInterval: 60_000, refetchOnWindowFocus: true })
const search = ref(""), status = ref("active")
const list = computed(() => (q.data.value?.data ?? []).filter((c) => (!status.value || c.status === status.value) && `${c.code} ${c.name} ${c.partner} ${c.project} ${c.people.map((p) => p.name).join(" ")}`.toLocaleLowerCase("vi").includes(search.value.toLocaleLowerCase("vi"))))
const open = ref(new Set<string>())
const toggle = (id: string) => { const s = new Set(open.value); s.has(id) ? s.delete(id) : s.add(id); open.value = s }
const fmt = (r: Rate | null | undefined) => (!r ? "—" : r.kind === "percent" ? `${(r.amount / 100).toLocaleString("vi-VN")}%` : `${full(r.amount)} đ`)
const first = (r: Rate) => (r.first == null ? "—" : r.kind === "percent" ? `${(r.first / 100).toLocaleString("vi-VN")}%` : `${full(r.first)} đ`)
const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString("vi-VN", { dateStyle: "short", timeStyle: "short" }) : "—")
const STATUS: Record<string, string> = { active: "Đang chạy", paused: "Tạm dừng", ended: "Kết thúc" }
</script>

<template>
  <div class="bi-page">
    <section class="v v-full">
      <header class="v-h">
        <div><h4>Bảng hoa hồng · lấy trực tiếp từ HUB</h4><p class="bi-muted">Đối tác trả, mức mặc định cho thành viên và mức riêng từng người (Khoán hoa hồng do admin đặt, Chia hoa hồng do quản lý đặt). HUB sửa là bảng tự cập nhật và có Thông báo.<template v-if="q.dataUpdatedAt.value"> Lấy lúc {{ new Date(q.dataUpdatedAt.value).toLocaleTimeString("vi-VN") }}.</template></p></div>
        <div class="frm-inline">
          <input v-model="search" type="search" class="ct-search" placeholder="Tìm chiến dịch, đối tác, người" aria-label="Tìm" />
          <BiSelect v-model="status" label="Trạng thái" clearable placeholder="Mọi trạng thái" :options="[{ value: 'active', label: 'Đang chạy' }, { value: 'paused', label: 'Tạm dừng' }]" />
        </div>
      </header>
      <BiSkeleton v-if="q.isPending.value" kind="table" />
      <p v-else-if="q.isError.value" class="bi-notice is-error" role="alert">{{ (q.error.value as Error).message }}</p>
      <div v-else class="v-scroll v-scroll--tall">
        <table class="v-table v-table--sticky">
          <thead><tr><th>Chiến dịch</th><th>Đối tác / Dự án</th><th class="n">Đối tác trả</th><th class="n">Mặc định thành viên</th><th class="n">Mức riêng</th><th>Cập nhật gần nhất</th></tr></thead>
          <tbody>
            <template v-for="c in list" :key="c.id">
              <tr class="row-click" @click="toggle(c.id)">
                <td><component :is="open.has(c.id) ? ChevronDown : ChevronRight" :size="14" class="ct-chev" /><b>{{ c.code }}</b> <small class="bi-muted">{{ c.name }}</small><span v-if="c.status !== 'active'" class="ct-st">{{ STATUS[c.status] || c.status }}</span></td>
                <td>{{ c.partner || "—" }} <small class="bi-muted">{{ c.project }}</small></td>
                <td class="n"><b>{{ fmt(c.partner_rate) }}</b></td><td class="n">{{ fmt(c.member_rate) }}</td>
                <td class="n">{{ c.people.length ? `${c.people.length} người` : "—" }}</td><td>{{ when(c.updated_at) }}</td>
              </tr>
              <tr v-if="open.has(c.id)" class="ct-sub"><td colspan="6">
                <p v-if="!c.people.length" class="bi-muted">Chưa ai có mức riêng: mọi người nhận mức mặc định {{ fmt(c.member_rate) }}.</p>
                <table v-else class="v-table"><thead><tr><th>Người</th><th>Đặt ở</th><th>Cấp</th><th class="n">Mức</th><th class="n">Kỳ 1 (tuần)</th><th>Cập nhật</th></tr></thead>
                  <tbody><tr v-for="(p, i) in c.people" :key="i"><td>{{ p.name }} <small class="bi-muted">{{ p.email }}</small></td><td>{{ p.source === "khoan" ? "Khoán hoa hồng (admin)" : `Chia hoa hồng${p.set_by ? " · " + p.set_by : ""}` }}</td><td>{{ p.level || "—" }}</td><td class="n"><b>{{ fmt(p.rate) }}</b></td><td class="n">{{ first(p.rate) }}</td><td>{{ when(p.updated_at) }}</td></tr></tbody>
                </table>
              </td></tr>
            </template>
            <tr v-if="!list.length"><td colspan="6" class="v-empty">Không có chiến dịch khớp bộ lọc.</td></tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<style scoped>
.ct-search { width: 240px; height: 32px; padding: 0 10px; border: 1px solid #8a8886; border-radius: 2px; }
.ct-chev { vertical-align: middle; margin-right: 4px; color: #605e5c; }
.ct-st { margin-left: 6px; padding: 0 6px; border-radius: 2px; background: #F3F2F1; color: #605E5C; font-size: 11px; }
.ct-sub > td { background: #FAF9F8; padding: 8px 12px 12px 30px !important; }
</style>
