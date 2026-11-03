<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { baseStatusLabels, statusColorHex, useOrderStatuses } from "~/composables/useOrderStatuses"

// Chi tiết case (owner, 2026-10-31: "Lead có thể bấm vào để xem chi tiết, và tất cả đều xem được Lịch sử xử lý"): a
// Power BI style details pane — the row's own fields as the report shows them, then the status steps
// (GET /reconcile/cases/{id}/history, open to everyone who reads Đối soát).
type Step = { at: string; source: "hub" | "partner"; status?: string; biz_status?: string; partner_status?: string; hub_at?: string }
const props = defineProps<{ id: string; title: string; fields: { label: string; value: string }[] }>()
const emit = defineEmits<{ close: [] }>()
const hist = useQuery({ queryKey: computed(() => ["/api/v1/tenant/reconcile/cases", props.id, "history"]), queryFn: () => api<{ data: Step[] }>(`/api/v1/tenant/reconcile/cases/${props.id}/history`) })
// Lịch sử gán Publisher (owner, 2026-11-01: "cũng không có lịch sử gán gì luôn à?"): each time the case was given or
// moved to a Publisher, with who did it and why (GET /reconcile/cases/{id}/assignments).
type Move = { at: string; from: string; from_code: string; to: string; to_code: string; reason: string; by: string }
const moves = useQuery({ queryKey: computed(() => ["/api/v1/tenant/reconcile/cases", props.id, "assignments"]), queryFn: () => api<{ data: Move[] }>(`/api/v1/tenant/reconcile/cases/${props.id}/assignments`) })
const movesDesc = computed(() => [...(moves.data.value?.data ?? [])].reverse())
const statuses = useOrderStatuses()
const steps = computed(() => [...(hist.data.value?.data ?? [])].sort((a, b) => b.at.localeCompare(a.at)))
const when = (iso: string) => new Date(iso).toLocaleString("vi-VN", { hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit", year: "numeric" })
const name = (s: Step) => statuses.label(s.biz_status) || baseStatusLabels[s.status ?? ""]?.split(" (")[0] || s.status || s.biz_status || "—"
const tone = (s: Step) => statusColorHex[statuses.color(s.biz_status)] || ({ approved: "#107C10", paid: "#107C10", rejected: "#A4262C", cancelled: "#A4262C", hold: "#8764B8" } as Record<string, string>)[s.status ?? ""] || "#605E5C"
function onKey(e: KeyboardEvent) { if (e.key === "Escape") emit("close") }
onMounted(() => window.addEventListener("keydown", onKey))
onBeforeUnmount(() => window.removeEventListener("keydown", onKey))
</script>

<template>
  <aside class="cd" role="dialog" aria-modal="false" :aria-label="`Chi tiết case ${title}`">
    <header class="cd__h"><div><small>Chi tiết case</small><h3>{{ title }}</h3></div><button type="button" class="cd__x" aria-label="Đóng" @click="emit('close')"><X :size="16" /></button></header>
    <div class="cd__body">
      <dl class="cd__f"><template v-for="f in fields" :key="f.label"><dt>{{ f.label }}</dt><dd>{{ f.value || "—" }}</dd></template></dl>
      <h4>Lịch sử gán Publisher</h4>
      <p v-if="moves.data.value && !movesDesc.length" class="bi-muted">Chưa gán / gán lại lần nào trên Đối soát.</p>
      <ol v-else class="cd__tl">
        <li v-for="(m, i) in movesDesc" :key="i" style="--tone: #118DFF">
          <b>{{ m.from ? `${m.from} → ${m.to}` : `Gán cho ${m.to}` }}<small v-if="m.to_code" class="bi-muted"> {{ m.to_code }}</small></b>
          <span class="bi-muted">{{ when(m.at) }} · {{ m.by || "—" }}<template v-if="m.reason"> · {{ m.reason }}</template></span>
        </li>
      </ol>
      <h4>Lịch sử xử lý</h4>
      <p v-if="hist.isError.value" class="bi-notice is-error" role="alert">{{ (hist.error.value as Error).message }}</p>
      <p v-else-if="hist.data.value && !steps.length" class="bi-muted">Chưa có bước xử lý nào được ghi.</p>
      <ol v-else class="cd__tl">
        <li v-for="(s, i) in steps" :key="i" :style="{ '--tone': tone(s) }">
          <b>{{ name(s) }}</b>
          <span class="bi-muted">{{ when(s.at) }} · {{ s.source === "partner" ? "Đối tác cập nhật" : "HUB ghi nhận" }}<template v-if="s.partner_status"> · mã đối tác {{ s.partner_status }}</template></span>
        </li>
      </ol>
    </div>
  </aside>
</template>

<style scoped>
.cd { position: fixed; top: 88px; right: 0; bottom: 34px; z-index: 40; display: flex; flex-direction: column; width: 380px; background: #fff; border-left: 1px solid #E1DFDD; box-shadow: -6.4px 0 14.4px #00000014; color: #252423; }
.cd__h { display: flex; align-items: flex-start; justify-content: space-between; gap: 8px; padding: 14px 16px 10px; border-bottom: 1px solid #E1DFDD; }
.cd__h small { color: #605E5C; font-size: 12px; }
.cd__h h3 { margin: 2px 0 0; font-size: 18px; font-weight: 600; color: #252423 !important; word-break: break-all; }
.cd__x { display: grid; place-items: center; width: 28px; height: 28px; border: 0; border-radius: 2px; background: transparent; color: #605E5C; cursor: pointer; }
.cd__x:hover { background: #F3F2F1; color: #252423; }
.cd__body { flex: 1; overflow: auto; padding: 12px 16px 20px; }
.cd__f { display: grid; grid-template-columns: 130px 1fr; gap: 6px 12px; margin: 0 0 18px; font-size: 13px; }
.cd__f dt { color: #605E5C; }
.cd__f dd { margin: 0; font-weight: 600; word-break: break-word; }
.cd__body h4 { margin: 0 0 10px; font-size: 14px; font-weight: 600; color: #252423 !important; }
.cd__tl { list-style: none; margin: 0; padding: 0 0 0 14px; border-left: 2px solid #E1DFDD; display: grid; gap: 12px; }
.cd__tl li { position: relative; display: grid; gap: 2px; font-size: 13px; }
.cd__tl li::before { content: ""; position: absolute; left: -20px; top: 4px; width: 10px; height: 10px; border-radius: 50%; background: var(--tone); box-shadow: 0 0 0 2px #fff; }
.cd__tl b { color: var(--tone); font-weight: 600; }
.cd__tl span { font-size: 12px; }
</style>
