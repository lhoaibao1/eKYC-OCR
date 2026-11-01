<script setup lang="ts">
import { ClipboardPaste, Plus, Trash2, Users, UserRound } from "lucide-vue-next"

// Nạp hoa hồng trên web (owner, 2026-10-20: "nhập file lên hoặc là nhập trên web lun được k, rồi có nhiều kiểu nhập
// này kia"): one period for the batch, then rows typed per person, pasted from Excel, or one amount for many people.
// The rows go to POST /payouts/import-rows — the same check and preview as the file — before anything is recorded.
export type EntryRow = { code: string; period: string; gross: string; tax: string; note: string }
const open = defineModel<boolean>("open", { default: false })
defineProps<{ busy?: boolean }>()
const emit = defineEmits<{ check: [rows: EntryRow[], label: string, releaseAt: string] }>()

type Member = { id: string; name: string; rd_code?: string; no_tax?: boolean; status?: string }
const names = useNetworkNames()
const members = computed(() => ((names.publishers.data.value?.data ?? []) as unknown as Member[]).filter((m) => m.rd_code))
const byCode = computed(() => new Map(members.value.map((m) => [String(m.rd_code).toUpperCase(), m])))
const options = computed(() => members.value.map((m) => ({ value: String(m.rd_code), label: `${m.name} · ${m.rd_code}${m.no_tax ? " · không trừ thuế" : ""}` })).sort((a, b) => a.label.localeCompare(b.label, "vi")))
const noTax = (code: string) => Boolean(byCode.value.get(code.toUpperCase())?.no_tax)

const mode = ref<"each" | "paste" | "same">("each")
const period = ref("")
// Cho rút từ ngày (owner, 2026-10-23: "hạn cho rút ở đâu … mỗi lần lên là sẽ có Hoa hồng tạm tính"): chosen for every
// load; until that day the money is hoa hồng tạm tính, today = withdrawable at once.
const today = () => new Date().toLocaleDateString("sv-SE", { timeZone: "Asia/Ho_Chi_Minh" })
const releaseAt = ref("")
const releaseHint = computed(() => !releaseAt.value ? "Trước ngày này là hoa hồng tạm tính, chưa rút được" : releaseAt.value <= today() ? "Hôm nay — nạp xong rút được ngay" : `Tạm tính tới ${releaseAt.value.split("-").reverse().join("/")}, tới ngày tự cho rút và báo từng người`)
const toText = (n: number | null) => (n ? String(n) : "")
// Thuế TNCN is a % of Hoa hồng (owner, 2026-10-23: "thuế TNCN là % chứ, 5-10-15-20%").
const taxOptions = [{ value: "", label: "Không trừ" }, ...[5, 10, 15, 20].map((n) => ({ value: `${n}%`, label: `${n}%` }))]
const taxOf = (gross: number | null, pct: string) => (gross && pct ? Math.round((gross * parseFloat(pct)) / 100) : 0)

// 1. Từng người
type Line = { code: string; gross: number | null; tax: string; note: string }
const lines = ref<Line[]>([{ code: "", gross: null, tax: "", note: "" }])
const addLine = () => lines.value.push({ code: "", gross: null, tax: "", note: "" })
watch(open, (v) => {
  if (v && !lines.value.length) addLine()
})

// 2. Dán từ Excel: Mã NV | Hoa hồng | Thuế TNCN | Ghi chú (tab or ; separated), a header line is skipped.
const pasted = ref("")
const pastedRows = computed(() => pasted.value.split(/\r?\n/).map((l) => l.split(/\t|;/).map((c) => c.trim())).filter((c) => c[0] && !/^m[ãa]/i.test(c[0]!)))
const unknownPasted = computed(() => pastedRows.value.filter((c) => !byCode.value.has(c[0]!.toUpperCase())).map((c) => c[0]))

// 3. Cùng số tiền cho nhiều người
const many = ref<string[]>([])
const manyPick = ref("")
watch(manyPick, (v) => { if (v && !many.value.includes(v)) many.value.push(v); if (v) nextTick(() => { manyPick.value = "" }) })
const manyGross = ref<number | null>(null)
const manyNote = ref("")
const manyTax = ref("")

const rows = computed<EntryRow[]>(() => {
  const p = period.value.trim()
  if (mode.value === "each") return lines.value.filter((l) => l.code && l.gross).map((l) => ({ code: l.code, period: p, gross: toText(l.gross), tax: noTax(l.code) ? "" : l.tax, note: l.note }))
  if (mode.value === "paste") return pastedRows.value.map((c) => ({ code: c[0] ?? "", period: p, gross: c[1] ?? "", tax: c[2] ?? "", note: c[3] ?? "" }))
  return many.value.filter(() => manyGross.value).map((code) => ({ code, period: p, gross: toText(manyGross.value), tax: noTax(code) ? "" : manyTax.value, note: manyNote.value }))
})
const total = computed(() => rows.value.reduce((n, r) => n + (Number(String(r.gross).replace(/[.,\s]/g, "")) || 0), 0))
const label = computed(() => ({ each: "Nhập từng người", paste: "Dán từ Excel", same: "Cùng số tiền cho nhiều người" })[mode.value] + (period.value.trim() ? ` · ${period.value.trim()}` : ""))
const ready = computed(() => period.value.trim() && releaseAt.value && rows.value.length > 0)
function reset() {
  lines.value = [{ code: "", gross: null, tax: "", note: "" }]
  manyTax.value = ""
  releaseAt.value = ""
  pasted.value = ""
  many.value = []
  manyGross.value = null
  manyNote.value = ""
}
defineExpose({ reset })
const nameOf = (code: string) => byCode.value.get(code.toUpperCase())?.name ?? code
</script>
<template>
  <FormDialog v-model:open="open" title="Nạp hoa hồng trên web" description="Chọn kỳ, nhập theo một trong ba cách, bấm Kiểm tra. HUB kiểm tra như file Excel rồi mới nạp vào số dư." size="lg">
    <div class="ce">
      <div class="ce-top">
        <Field label="Kỳ *"><Input v-model="period" maxlength="40" placeholder="VD: T10/2026 hoặc Kỳ 2 Tuần 1" /></Field>
        <Field label="Cho rút từ ngày *"><Input v-model="releaseAt" type="date" :min="today()" /><small class="ce-hint ce-hint--sm">{{ releaseHint }}</small></Field>
      </div>

      <div class="ce-modes">
        <button type="button" :aria-pressed="mode === 'each'" @click="mode = 'each'"><UserRound :size="15" /> Từng người</button>
        <button type="button" :aria-pressed="mode === 'paste'" @click="mode = 'paste'"><ClipboardPaste :size="15" /> Dán từ Excel</button>
        <button type="button" :aria-pressed="mode === 'same'" @click="mode = 'same'"><Users :size="15" /> Cùng số tiền cho nhiều người</button>
      </div>

      <section v-if="mode === 'each'" class="ce-each">
        <div class="ce-head"><span>Thành viên</span><span>Hoa hồng</span><span>Thuế TNCN (%)</span><span>Ghi chú</span><span /></div>
        <div v-for="(l, i) in lines" :key="i" class="ce-line">
          <Combobox v-model="l.code" :options="options" placeholder="Tìm tên hoặc mã" />
          <RateInput v-model="l.gross" kind="fixed" placeholder="0" />
          <span v-if="l.code && noTax(l.code)" class="ce-notax">Không trừ thuế</span>
          <span v-else class="ce-tax"><Select v-model="l.tax" :options="taxOptions" placeholder="Không trừ" /><small v-if="taxOf(l.gross, l.tax)">−{{ taxOf(l.gross, l.tax).toLocaleString("vi-VN") }} đ</small></span>
          <Input v-model="l.note" maxlength="200" />
          <button type="button" class="ce-x" :aria-label="`Bỏ dòng ${i + 1}`" @click="lines.splice(i, 1)"><Trash2 :size="15" /></button>
        </div>
        <button type="button" class="ce-add" @click="addLine"><Plus :size="14" /> Thêm người</button>
      </section>

      <section v-else-if="mode === 'paste'" class="ce-paste">
        <p class="ce-hint">Copy từ Excel các cột theo thứ tự <b>Mã NV · Hoa hồng · Thuế TNCN · Ghi chú</b> (thuế ghi theo %, ví dụ 10%; thuế, ghi chú có thể để trống) rồi dán vào đây. Dòng tiêu đề được bỏ qua.</p>
        <Textarea v-model="pasted" rows="8" placeholder="RD260130&#9;1500000&#9;10%&#9;Thưởng tháng&#10;RD260131&#9;800000" />
        <p v-if="pastedRows.length" class="ce-hint">{{ pastedRows.length }} dòng<template v-if="unknownPasted.length"> · <span class="ce-bad">không có mã: {{ unknownPasted.join(", ") }}</span></template></p>
      </section>

      <section v-else class="ce-same">
        <Field label="Thêm người"><Combobox v-model="manyPick" :options="options.filter((o) => !many.includes(o.value))" placeholder="Tìm tên hoặc mã" /></Field>
        <div v-if="many.length" class="ce-chips">
          <span v-for="c in many" :key="c">{{ nameOf(c) }} <code>{{ c }}</code><button type="button" :aria-label="`Bỏ ${c}`" @click="many = many.filter((x) => x !== c)">×</button></span>
        </div>
        <div class="ce-two">
          <Field label="Hoa hồng mỗi người"><RateInput v-model="manyGross" kind="fixed" placeholder="0" /></Field>
          <Field label="Thuế TNCN (%)"><Select v-model="manyTax" :options="taxOptions" placeholder="Không trừ" /></Field>
          <Field label="Ghi chú"><Input v-model="manyNote" maxlength="200" placeholder="VD: Thưởng thi đua" /></Field>
        </div>
        <p class="ce-hint">Người được đánh dấu “không trừ thuế” thì không bị trừ dù chọn thuế ở đây.</p>
      </section>

      <div class="ce-foot">
        <span>{{ rows.length }} dòng · {{ total.toLocaleString("vi-VN") }} đ</span>
        <Button type="button" :disabled="busy || !ready" @click="emit('check', rows, label, releaseAt)">Kiểm tra</Button>
      </div>
    </div>
  </FormDialog>
</template>
<style scoped>
.ce { display: grid; gap: 14px; }
.ce-top { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; align-items: start; }
.ce-hint--sm { display: block; margin-top: 4px; font-size: .78rem; }
.ce-modes { display: flex; flex-wrap: wrap; gap: 6px; }
/* One look for every field in the dialog: same height, same corners. */
.ce :deep(input:not([type="checkbox"]):not([type="radio"])), .ce :deep(.hub-field), .ce :deep(textarea) { border-radius: 10px !important; }
.ce :deep(input:not([type="checkbox"]):not([type="radio"])), .ce :deep(.hub-field) { height: 42px !important; min-height: 42px !important; }
.ce :deep(.hub-field input) { height: 100% !important; min-height: 0 !important; border: 0 !important; }
.ce-modes button { display: inline-flex; align-items: center; gap: 7px; height: 38px; padding: 0 14px; border-radius: 10px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .88rem; font-weight: 600; cursor: pointer; }
.ce-modes button[aria-pressed="true"] { border-color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 9%, transparent); color: var(--hub-accent, #6d4aff); }
.ce-each { display: grid; gap: 8px; }
.ce-head, .ce-line { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1.1fr) minmax(0, 1.1fr) minmax(0, 1fr) 32px; align-items: center; gap: 8px; }
.ce-head span { font-size: .74rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.ce-tax { display: grid; gap: 2px; }
.ce-tax small { font-size: .74rem; color: var(--hub-muted, var(--color-body-subtle)); }
.ce-notax { display: flex; align-items: center; height: 40px; padding: 0 10px; border-radius: 10px; background: color-mix(in srgb, currentColor 6%, transparent); font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.ce-x { display: grid; place-items: center; width: 32px; height: 32px; border: 0; border-radius: 8px; background: transparent; color: var(--hub-muted, #6b7280); cursor: pointer; }
.ce-x:hover { color: #dc2626; }
.ce-add { justify-self: start; display: inline-flex; align-items: center; gap: 6px; height: 34px; padding: 0 12px; border-radius: 9px; border: 1px dashed var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .86rem; font-weight: 600; cursor: pointer; }
.ce-add:hover { border-color: var(--hub-accent, #6d4aff); color: var(--hub-accent, #6d4aff); }
.ce-paste, .ce-same { display: grid; gap: 10px; }
.ce-hint { margin: 0; font-size: .84rem; color: var(--hub-muted, var(--color-body-subtle)); }
.ce-bad { color: #dc2626; font-weight: 600; }
.ce-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.ce-chips span { display: inline-flex; align-items: center; gap: 6px; height: 30px; padding: 0 4px 0 10px; border-radius: 8px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); font-size: .84rem; font-weight: 600; }
.ce-chips button { width: 22px; height: 22px; border: 0; border-radius: 6px; background: transparent; color: inherit; font-size: 1rem; cursor: pointer; }
.ce-two { display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 12px; }
@media (max-width: 640px) { .ce-two, .ce-top { grid-template-columns: 1fr; } }
.ce-foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; padding-top: 10px; border-top: 1px solid var(--hub-line, var(--color-border-default)); font-size: .88rem; font-weight: 600; }
@media (max-width: 767px) {
  .ce-head { display: none; }
  .ce-line { grid-template-columns: 1fr 1fr 32px; padding-bottom: 8px; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
  .ce-line > :first-child { grid-column: 1 / -1; }
  .ce-two { grid-template-columns: 1fr; }
}
</style>
