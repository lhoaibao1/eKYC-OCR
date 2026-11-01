<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowDown, ArrowUp, Plus, RotateCcw, Save, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { leadFieldKinds, slugKey, type LeadField } from "~/lib/affiliate/leadFields"

// Settings → Trường báo cáo: the install's standard lead/order fields (names, order, masking). Which partner field
// fills each one is written in each project's config file (owner, 2026-10-02), shown on the project's tab Cấu hình.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Data = { fields: LeadField[]; defaults: LeadField[] }

const { can } = useAccess()
const campaignList = useQuery({ queryKey: ["/api/v1/campaigns"], enabled: computed(() => can("campaigns.manage")), queryFn: () => api<{ data: { id: string; name: string; slug?: string }[] }>("/api/v1/campaigns") })
const client = useQueryClient()
const key = ["/api/v1/tenant/lead-fields"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Data }>("/api/v1/tenant/lead-fields") })
type Row = LeadField & { fresh?: boolean }
const rows = ref<Row[]>([])
watch(() => query.data.value?.data.fields, (f) => { if (f) rows.value = f.map((x) => ({ ...x })) }, { immediate: true })
const dirty = computed(() => JSON.stringify(rows.value.map(({ fresh, ...x }) => x)) !== JSON.stringify(query.data.value?.data.fields ?? []))

function add() {
  rows.value.push({ key: "", label: "", kind: "text", mask: false, fresh: true })
}
function labelChanged(r: Row) {
  if (r.fresh) r.key = slugKey(r.label)
}
function move(i: number, d: number) {
  const j = i + d
  if (j < 0 || j >= rows.value.length) return
  const list = [...rows.value]
  ;[list[i], list[j]] = [list[j]!, list[i]!]
  rows.value = list
}
function remove(i: number) {
  rows.value.splice(i, 1)
}
async function restore() {
  if ((await askConfirm({ kind: "undo", title: "Đưa danh sách về mặc định? Trường bạn tự thêm sẽ bị bỏ khỏi danh sách.", ok: "Về mặc định" }))) rows.value = (query.data.value?.data.defaults ?? []).map((x) => ({ ...x }))
}
const saving = ref(false)
async function save() {
  saving.value = true
  try {
    const fields = rows.value.filter((r) => r.label.trim()).map(({ fresh, ...x }) => x)
    client.setQueryData(key, await api<{ data: Data }>("/api/v1/tenant/lead-fields", { method: "PUT", body: { fields } }))
    await client.invalidateQueries({ queryKey: ["/api/v1/conversions"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/leads"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    toast({ tone: "success", title: "Đã lưu trường báo cáo" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <div class="rfp">
    <PhoneHead title="Trường báo cáo đơn" />
    <div class="rfp__top">
      <div>
        <NuxtLink to="/setting" class="rfp__back">← Cài đặt</NuxtLink>
        <h1>Trường báo cáo đơn</h1>
        <p>Đặt tên các cột hiển thị trong Lead / Đơn hàng. Sau khi lưu cột, chọn chiến dịch bên dưới để gán trường dữ liệu đối tác vào từng cột. Mỗi chiến dịch có map riêng, áp dụng cho cả API và postback.</p>
      </div>
      <div class="rfp__acts">
        <button type="button" class="rfp__ghost" @click="restore"><RotateCcw :size="14" /> Mặc định</button>
        <Button type="button" :disabled="!dirty || saving" @click="save"><Save :size="15" /> {{ "Lưu" }}</Button>
      </div>
    </div>

    <section class="nova-card rfp__card">
      <div class="rfp__head">
        <span>Tên hiển thị</span><span>Mã trường</span><span>Kiểu</span><span title="Che bớt với người chỉ xem đơn của mình">Che bớt</span><span />
      </div>
      <div v-for="(r, i) in rows" :key="i" class="rfp__row">
        <Input v-model="r.label" placeholder="VD: Tên khách hàng" @update:model-value="labelChanged(r)" />
        <Input v-model="r.key" :disabled="!r.fresh" spellcheck="false" placeholder="customer_name" class="rfp__code" />
        <Select v-model="r.kind" :options="leadFieldKinds" placeholder="" />
        <label class="rfp__check"><input v-model="r.mask" type="checkbox" /> <span class="rfp__check-text">Che</span></label>
        <span class="rfp__tools">
          <button type="button" title="Lên" :disabled="i === 0" @click="move(i, -1)"><ArrowUp :size="15" /></button>
          <button type="button" title="Xuống" :disabled="i === rows.length - 1" @click="move(i, 1)"><ArrowDown :size="15" /></button>
          <button type="button" title="Bỏ trường" class="rfp__del" @click="remove(i)"><Trash2 :size="15" /></button>
        </span>
      </div>
      <button type="button" class="rfp__add" @click="add"><Plus :size="15" /> Thêm trường</button>
      <p class="rfp__hint">
        Mã trường cố định sau khi lưu, vì các chiến dịch gán macro theo mã này. Nếu đối tác gửi tham số trùng tên mã trường (vd. <code>sub_id</code>) thì tự nhận, không cần gán.
        “Che” làm mờ một phần giá trị (091****678) với người chỉ xem đơn của chính mình; quản trị vẫn thấy đủ.
      </p>
    </section>
    <section v-if="can('campaigns.manage')" class="nova-card rfp__card">
      <h2>Cột lấy từ trường nào của đối tác</h2>
      <p class="rfp__hint">Mỗi dự án ghi trong file cấu hình riêng (viết theo tài liệu đối tác), không map tay. Xem ở tab <b>Cấu hình</b> của từng dự án:</p>
      <ErrorState v-if="campaignList.isError.value" body="Tải lại trang để thử lại." title="Không tải được danh sách chiến dịch" />
      <ul class="rfp__links">
        <li v-for="c in campaignList.data.value?.data ?? []" :key="c.id"><NuxtLink :to="`/campaigns/${encodeURIComponent(c.slug || c.id)}?tab=config`">{{ c.name }}</NuxtLink> <code v-if="c.slug">{{ c.slug }}</code></li>
      </ul>
    </section>
  </div>
</template>
<style scoped>
.rfp { display: grid; gap: 16px; max-width: 980px; }
.rfp__links { margin: 0; padding-left: 18px; display: grid; gap: 4px; font-size: .9rem; }
.rfp__links a { color: var(--hub-accent, #6d4aff); }
.rfp__top { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.rfp__top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.rfp__top p { margin: 6px 0 0; max-width: 680px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.rfp__back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.rfp :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.rfp__acts { display: flex; gap: 8px; align-items: center; }
.rfp__ghost { display: inline-flex; align-items: center; gap: 6px; padding: 7px 12px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .86rem; cursor: pointer; }
.rfp__card { display: grid; gap: 8px; }
.rfp__head, .rfp__row { display: grid; grid-template-columns: minmax(0, 1.5fr) minmax(0, 1.2fr) minmax(0, 1fr) 64px 104px; gap: 10px; align-items: center; }
.rfp__head { font-size: .78rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); text-transform: uppercase; letter-spacing: .03em; }
.rfp__code :deep(input), .rfp__code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .85rem; }
.rfp__check { display: inline-flex; align-items: center; gap: 6px; font-size: .86rem; cursor: pointer; }
.rfp__check-text { display: none; }
.rfp__tools { display: inline-flex; gap: 2px; justify-content: flex-end; }
.rfp__tools button { display: inline-grid; place-items: center; width: 32px; height: 32px; border: 0; border-radius: 8px; background: transparent; color: inherit; cursor: pointer; }
.rfp__tools button:hover:not(:disabled) { background: color-mix(in srgb, currentColor 8%, transparent); }
.rfp__tools button:disabled { opacity: .3; cursor: default; }
.rfp__del { color: #dc2626 !important; }
.rfp__add { justify-self: start; display: inline-flex; align-items: center; gap: 6px; margin-top: 4px; padding: 7px 14px; border: 1px dashed var(--color-border-default); border-radius: 999px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .88rem; cursor: pointer; }
.rfp__hint { margin: 6px 0 0; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); line-height: 1.55; }
.rfp__hint code { padding: 1px 5px; border-radius: 5px; background: color-mix(in srgb, currentColor 8%, transparent); }
.rfp__muted { color: var(--hub-muted, var(--color-body-subtle)); font-size: .9rem; }
@media (max-width: 720px) {
  .rfp__head { display: none; }
  .rfp__row { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); padding: 10px 0; border-top: 1px solid var(--color-border-default); }
  .rfp__check-text { display: inline; }
}
</style>
