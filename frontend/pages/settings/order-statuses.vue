<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { ArrowDown, ArrowUp, Plus, RotateCcw, Save, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { statusApplicationMessage, type StatusApplication } from "~/lib/statusApplication"
import { toast } from "~/stores/toast"
import { slugKey } from "~/lib/affiliate/leadFields"
import { orderStatusKey, statusColorHex, type OrderStatus } from "~/composables/useOrderStatuses"

// Settings → Trạng thái đơn: the unit's own order statuses. Partner statuses are mapped onto these; each one says
// how it counts for money (commission is only written for "Ghi hoa hồng").
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const { query } = useOrderStatuses()
type Row = OrderStatus & { fresh?: boolean }
const rows = ref<(Row & { prev?: string })[]>([])
watch(() => query.data.value?.data.statuses, (l) => { if (l) rows.value = l.map((x) => ({ ...x })) }, { immediate: true })
const dirty = computed(() => JSON.stringify(rows.value.map(({ fresh, prev, ...x }) => x)) !== JSON.stringify(query.data.value?.data.statuses ?? []))
// Only one question for the owner: does this status earn the member's bonus? Yes = approved. No keeps the status's
// non-paying kind (waiting / rejected / cancelled) so reports still count them apart; a new one starts as waiting.
const bonusOptions = [{ value: "yes", label: "Có" }, { value: "no", label: "Không" }]
const bonusOf = (r: Row) => (r.base === "approved" ? "yes" : "no")
function setBonus(r: Row & { prev?: string }, v: string) {
  if (v === "yes") {
    if (r.base !== "approved") r.prev = r.base
    r.base = "approved"
  } else if (r.base === "approved") {
    r.base = r.prev && r.prev !== "approved" ? r.prev : "pending"
  }
}
const colors = [
  { value: "blue", label: "Xanh dương" }, { value: "sky", label: "Xanh trời" }, { value: "teal", label: "Xanh ngọc" },
  { value: "green", label: "Xanh lá" }, { value: "amber", label: "Vàng" }, { value: "orange", label: "Cam" }, { value: "red", label: "Đỏ" },
  { value: "pink", label: "Hồng" }, { value: "violet", label: "Tím" }, { value: "indigo", label: "Chàm" }, { value: "gray", label: "Xám" },
]
function add() { rows.value.push({ key: "", label: "", base: "pending", color: "blue", fresh: true }) }
function labelChanged(r: Row) { if (r.fresh) r.key = slugKey(r.label) }
function move(i: number, d: number) {
  const j = i + d
  if (j < 0 || j >= rows.value.length) return
  const l = [...rows.value]; [l[i], l[j]] = [l[j]!, l[i]!]; rows.value = l
}
async function restore() {
  if ((await askConfirm({ kind: "undo", title: "Đưa danh sách về mặc định?", ok: "Về mặc định" }))) rows.value = (query.data.value?.data.defaults ?? []).map((x) => ({ ...x }))
}
const application=ref<StatusApplication>()
const saving = ref(false)
async function save() {
  saving.value = true
  try {
    const statuses = rows.value.filter((r) => r.label.trim()).map(({ fresh, prev, ...x }) => x)
    const result=await api<{data:{statuses:OrderStatus[];defaults:OrderStatus[];application:StatusApplication}}>("/api/v1/tenant/order-statuses", { method: "PUT", body: { statuses } })
    client.setQueryData(orderStatusKey,result)
    application.value=result.data.application
    await client.invalidateQueries({predicate:q=>['/api/v1/tenant/reconcile','/api/v1/conversions','/api/v1/leads'].includes(String(q.queryKey[0]))})
    toast({ tone:application.value?.failed||application.value?.blocked?"error":"success",title:statusApplicationMessage(application.value) })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <div class="osp">
    <PhoneHead title="Trạng thái đơn" />
    <div class="osp__top">
      <div>
        <NuxtLink to="/setting" class="osp__back">← Cài đặt</NuxtLink>
        <h1>Trạng thái đơn</h1>
        <p>Trạng thái bên mình. Trạng thái của đối tác (postback, đồng bộ API) được gán vào danh sách này. Cột “Ghi nhận bonus” = Có thì đơn ở trạng thái đó được cộng bonus / hoa hồng cho thành viên.</p>
      </div>
      <div class="osp__acts">
        <button type="button" class="osp__ghost" @click="restore"><RotateCcw :size="14" /> Mặc định</button>
        <Button type="button" :disabled="!dirty || saving" @click="save"><Save :size="15" /> {{saving?"Đang lưu và áp dụng…":"Lưu"}}</Button>
      </div>
    </div>
    <p v-if="application" class="osp__hint" role="status">{{statusApplicationMessage(application)}}<span v-for="detail in application.details" :key="detail" style="display:block">{{detail}}</span></p>
    <section class="nova-card osp__card">
      <div class="osp__row osp__row--head"><span>Tên trạng thái</span><span>Mã</span><span>Ghi nhận bonus</span><span>Màu</span><span /></div>
      <div v-for="(r, i) in rows" :key="i" class="osp__row">
        <Input v-model="r.label" placeholder="VD: Chờ giải ngân" maxlength="60" @update:model-value="labelChanged(r)" />
        <Input v-model="r.key" :disabled="!r.fresh" spellcheck="false" class="osp__code" />
        <Select :model-value="bonusOf(r)" :options="bonusOptions" placeholder="" @update:model-value="setBonus(r, String($event))" />
        <span class="osp__color"><i :style="{ background: statusColorHex[r.color] ?? '#6b7280' }" /><Select v-model="r.color" :options="colors" placeholder="" /></span>
        <span class="osp__tools">
          <button type="button" title="Lên" :disabled="i === 0" @click="move(i, -1)"><ArrowUp :size="15" /></button>
          <button type="button" title="Xuống" :disabled="i === rows.length - 1" @click="move(i, 1)"><ArrowDown :size="15" /></button>
          <button type="button" title="Bỏ" class="osp__del" @click="rows.splice(i, 1)"><Trash2 :size="15" /></button>
        </span>
      </div>
      <button type="button" class="osp__add" @click="add"><Plus :size="15" /> Thêm trạng thái</button>
      <p class="osp__hint">Mã cố định sau khi lưu vì bảng map của các dự án trỏ theo mã. Bỏ một trạng thái đang được dùng thì đơn cũ vẫn giữ tiền, chỉ mất tên hiển thị.</p>
    </section>
  </div>
</template>
<style scoped>
.osp { display: grid; gap: 16px; max-width: 1080px; }
.osp :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.osp__top { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.osp__top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.osp__top p { margin: 6px 0 0; max-width: 720px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.osp__back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.osp__acts { display: flex; gap: 8px; }
.osp__ghost { display: inline-flex; align-items: center; gap: 6px; padding: 7px 12px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .86rem; cursor: pointer; }
.osp__card { display: grid; gap: 8px; }
.osp__row { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr) minmax(0, 1.3fr) minmax(0, .9fr) 104px; gap: 10px; align-items: center; }
.osp__row--head { font-size: .78rem; font-weight: 600; text-transform: uppercase; letter-spacing: .03em; color: var(--hub-muted, var(--color-body-subtle)); }
.osp__code, .osp__code :deep(input) { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .84rem; }
.osp__color { display: flex; align-items: center; gap: 6px; }
.osp__color > :last-child { flex: 1; min-width: 0; }
.osp__color i { flex: none; width: 12px; height: 12px; border-radius: 50%; }

.osp__tools { display: inline-flex; gap: 2px; justify-content: flex-end; }
.osp__tools button { display: inline-grid; place-items: center; width: 32px; height: 32px; border: 0; border-radius: 8px; background: transparent; color: inherit; cursor: pointer; }
.osp__tools button:disabled { opacity: .3; cursor: default; }
.osp__del { color: #dc2626 !important; }
.osp__add { justify-self: start; display: inline-flex; align-items: center; gap: 6px; padding: 7px 14px; border: 1px dashed var(--color-border-default); border-radius: 999px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .88rem; cursor: pointer; }
.osp__hint { margin: 4px 0 0; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
@media (max-width: 760px) { .osp__row--head { display: none; } .osp__row { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); padding: 10px 0; border-top: 1px solid var(--color-border-default); } }
</style>
