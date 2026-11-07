<script setup lang="ts">
import BiDialog from './BiDialog.vue'
import BiSkeleton from "./BiSkeleton.vue"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Paperclip, Plus, Trash2, Wand2 } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import BiPager from "./BiPager.vue"
import BiColumns from './BiColumns.vue'
import { useMyColumns } from '~/composables/useMyColumns'
import { biMoney, vMoney } from "~/lib/biMoney"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { type BiFile, type BiRow, day, fileUrl, full, today, uploadFinanceFile, saveXlsx } from "~/lib/bi"

// Tiền về (báo có): what a partner transferred, spread over its open cases — oldest first by default, or case by case
// for a partial payment (FE's 3 % of 3,7 %). What is not spread stays on the receipt to spread later. The bank
// statement / báo có goes with it as a file. Backend: finance.go.
type Receipt = { id: string; advertiser_id: string; partner: string; amount: number;vat_amount:number;net_amount:number; received_on: string; bank_ref: string; note: string; allocated: number; unallocated: number; cases: number; files: BiFile[] | null }

const client = useQueryClient(),owner=useBiOwner()
const partners = useQuery({ queryKey: computed(()=>["/api/v1/advertisers",owner.value]), queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/advertisers") })
const receipts = useQuery({ queryKey: computed(()=>["/api/v1/tenant/finance/receipts",owner.value]), queryFn: () => api<{ data: Receipt[] }>("/api/v1/tenant/finance/receipts") })
// Use all historical open cases, just as the allocation endpoint does.
const {query:open}=useReconciliation()

const form = reactive({ partner: "", amount: "",vat:"", day: today(), ref: "", note: "", mode: "auto" as "auto" | "pick" })
const file = ref<File | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)
const parsed=computed(()=>{try{return {amount:biMoney(form.amount)??0,vat:biMoney(form.vat)??0,error:''}}catch(e){return {amount:0,vat:0,error:(e as Error).message}}})
const amount=computed(()=>parsed.value.amount),vat=computed(()=>parsed.value.vat),budget=computed(()=>Math.max(0,amount.value-vat.value))
const cases = computed(() => (open.data.value?.data.rows ?? [])
  .filter((r) => r.partner_id === form.partner && (r.partner_left ?? 0) > 0)
  .sort((a, b) => a.approved_at.localeCompare(b.approved_at)))
const owing = computed(() => cases.value.reduce((n, r) => n + (r.partner_left ?? 0), 0))
const picked = reactive(new Map<string, number>())
watch(() => form.partner, () => picked.clear())
const pickedTotal = computed(() => [...picked.values()].reduce((n, v) => n + v, 0))
// Oldest first, as the server would do it, so the person sees where the money goes before saving.
const preview = computed(() => {
  if (form.mode !== "auto") return new Map<string, number>()
  const out = new Map<string, number>()
  let money = budget.value
  for (const r of cases.value) {
    if (money <= 0) break
    const take = Math.min(r.partner_left ?? 0, money)
    out.set(r.id, take)
    money -= take
  }
  return out
})
const spread = computed(() => (form.mode === "auto" ? [...preview.value.values()].reduce((n, v) => n + v, 0) : pickedTotal.value))
function toggle(r: BiRow) {
  if (picked.has(r.id)) return void picked.delete(r.id)
  const room = Math.max(0, budget.value - pickedTotal.value)
  picked.set(r.id, Math.min(r.partner_left ?? 0, room || (r.partner_left ?? 0)))
}
function setPick(r:BiRow,v:string){try{picked.set(r.id,Math.min(biMoney(v)??0,r.partner_left??0))}catch(e){toast({tone:'error',title:(e as Error).message})}}

const saving = ref(false),showForm=ref(false)
const draft=useBiDraft(()=>JSON.stringify({form,file:file.value?.name,picked:[...picked]}),saving)
function formatMoney(key:'amount'|'vat'){try{const n=biMoney(form[key]);form[key]=n==null?'':full(n)}catch{ /* Keep invalid input for correction. */ }}
async function save() {
  if(parsed.value.error)return void toast({tone:"error",title:parsed.value.error})
  if (!form.partner || amount.value <= 0) return void toast({ tone: "error", title: "Chọn đối tác và nhập số tiền về" })
  if(vat.value>amount.value)return void toast({tone:"error",title:"VAT không được lớn hơn tổng tiền về"})
  if (form.mode === "pick" && pickedTotal.value > budget.value) return void toast({ tone: "error", title: "Tổng phân bổ lớn hơn số tiền về" })
  const name = partners.data.value?.data.find((p) => p.id === form.partner)?.name ?? ""
  if (!(await askConfirm({ kind: "money", title: `Ghi nhận ${name} chuyển ${full(amount.value)} đ ngày ${day(form.day)}, phân bổ ${full(spread.value)} đ vào ${form.mode === "auto" ? preview.value.size : picked.size} case?`, ok: "Ghi nhận" }))) return
  saving.value = true
  try {
    const res = await api<{ data: { id: string } }>("/api/v1/tenant/finance/receipts", {
      method: "POST",
      body: {
        advertiser_id: form.partner, amount: amount.value,vat_amount:vat.value, received_on: form.day, bank_ref: form.ref.trim(), note: form.note.trim(),
        auto: form.mode === "auto", allocations: form.mode === "pick" ? [...picked.entries()].filter(([, v]) => v > 0).map(([conversion_id, a]) => ({ conversion_id, amount: a })) : [],
      },
    })
    if (file.value) await uploadFinanceFile("receipt", res.data.id, file.value).catch((err) => toast({ tone: "error", title: errorMessage(err, "Đã ghi nhận nhưng chưa tải được chứng từ") }))
    Object.assign(form, { amount: "",vat:"", ref: "", note: "" })
    file.value = null
    if (fileInput.value) fileInput.value.value = ""
    picked.clear()
    draft.markClean()
    showForm.value=false
    selected.value=res.data.id
    await refresh()
    toast({ tone: "success", title: "Đã ghi nhận tiền về" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không ghi nhận được") })
  } finally {
    saving.value = false
  }
}
async function refresh() {
  await Promise.all(["/api/v1/tenant/finance/receipts", "/api/v1/tenant/reconcile", "/api/v1/tenant/reconcile/payments", "/api/v1/tenant/finance/statements", "/api/v1/tenant/finance/receipt-allocations"].map((k) => client.invalidateQueries({ queryKey: [k] })))
}
async function spreadRest(r: Receipt) {
  if(!await askConfirm({kind:'money',title:`Phân bổ tiếp ${full(r.unallocated)} đ của ${r.partner}?`,body:'Chỉ phân bổ vào case còn nợ, theo thứ tự cũ nhất.',ok:'Phân bổ'}))return
  try {
    await api(`/api/v1/tenant/finance/receipts/${r.id}/allocate`, { method: "POST", body: { auto: true } })
    await refresh()
    toast({ tone: "success", title: "Đã phân bổ phần còn lại" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không phân bổ được") })
  }
}
async function remove(r: Receipt) {
  if (!(await askConfirm({ kind: "delete", title: `Xóa khoản ${r.partner} ${full(r.amount)} đ ngày ${day(r.received_on)}? Phần đã phân bổ vào ${r.cases} case cũng bị gỡ.`, ok: "Xóa" }))) return
  try {
    await api(`/api/v1/tenant/finance/receipts/${r.id}`, { method: "DELETE" })
    await refresh()
    toast({ tone: "success", title: "Đã xóa khoản tiền về" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  }
}
async function attach(r: Receipt, e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  if (!f) return
  try {
    await uploadFinanceFile("receipt", r.id, f)
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/finance/receipts"] })
    toast({ tone: "success", title: "Đã tải chứng từ" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tải được file") })
  } finally {
    input.value = ""
  }
}
const list = computed(() => receipts.data.value?.data ?? [])
const search=ref(''),state=ref(''),page=ref(1),size=ref(25),selected=ref(''),allocationSearch=ref(''),allocationPage=ref(1),allocationSize=ref(25)
const filtered=computed(()=>list.value.filter(r=>(!state.value||(state.value==='open'?r.unallocated>0:r.unallocated===0))&&`${r.partner} ${r.bank_ref} ${r.note} ${r.received_on}`.toLocaleLowerCase('vi').includes(search.value.toLocaleLowerCase('vi'))))
const shown=computed(()=>filtered.value.slice((page.value-1)*size.value,page.value*size.value))
watch([search,state,size],()=>page.value=1)
watch(filtered,rows=>{page.value=Math.min(page.value,Math.max(1,Math.ceil(rows.length/size.value)));if(selected.value&&!list.value.some(r=>r.id===selected.value))selected.value=''})
watch(owner,()=>{selected.value='';search.value='';page.value=1})
type Allocation={id:string;conversion_id:string;order:string;campaign_code:string;publisher:string;amount:number;paid_on:string;note:string}
const receipt=computed(()=>list.value.find(r=>r.id===selected.value))
// Lịch sử xử lý of the receipt (owner, 2026-10-31: "bấm vào xem chi tiết + lịch sử xử lý"; backend receipt_history.go).
type ReceiptStep={at:string;action:string;label:string;by:string;detail:string}
const receiptHistory=useQuery({queryKey:computed(()=>['/api/v1/tenant/finance/receipt-allocations',owner.value,selected.value,'history']),queryFn:()=>api<{data:ReceiptStep[]}>(`/api/v1/tenant/finance/receipts/${selected.value}/history`),enabled:computed(()=>!!selected.value)})
const stepWhen=(iso:string)=>new Date(iso).toLocaleString('vi-VN',{hour:'2-digit',minute:'2-digit',day:'2-digit',month:'2-digit',year:'numeric'})
const allocations=useQuery({queryKey:computed(()=>['/api/v1/tenant/finance/receipt-allocations',owner.value,selected.value]),queryFn:()=>api<{data:Allocation[]}>(`/api/v1/tenant/finance/receipts/${selected.value}/allocations`),enabled:computed(()=>!!selected.value)})
const filteredAllocations=computed(()=>(allocations.data.value?.data||[]).filter(a=>`${a.order} ${a.campaign_code} ${a.publisher}`.toLocaleLowerCase('vi').includes(allocationSearch.value.toLocaleLowerCase('vi'))))
const shownAllocations=computed(()=>filteredAllocations.value.slice((allocationPage.value-1)*allocationSize.value,allocationPage.value*allocationSize.value))
watch([selected,allocationSearch,allocationSize],()=>allocationPage.value=1)
watch(filteredAllocations,rows=>allocationPage.value=Math.min(allocationPage.value,Math.max(1,Math.ceil(rows.length/allocationSize.value))))
async function exportAllocations(){try{await saveXlsx(`phan-bo-${receipt.value?.received_on||''}`,['Mã đơn','Chiến dịch','Publisher','Ngày phân bổ','Số tiền','Ghi chú'],filteredAllocations.value.map(a=>[a.order,a.campaign_code,a.publisher,a.paid_on,a.amount,a.note]))}catch(e){toast({tone:'error',title:(e as Error).message})}}
const totals = computed(() => filtered.value.reduce((t, r) => ({ amount: t.amount + r.amount, left: t.left + r.unallocated }), { amount: 0, left: 0 }))
// Columns each person picks for themselves (owner, 2026-11-07: "làm tất cả các modules"). Excel export stays full.
const receiptCols=useMyColumns('ds.receipts',[{key:'received_on',label:'Ngày'},{key:'partner',label:'Đối tác',required:true},{key:'amount',label:'Số tiền',cls:'n'},{key:'vat_amount',label:'VAT',cls:'n'},{key:'net_amount',label:'Chưa VAT',cls:'n'},{key:'allocated',label:'Đã phân bổ',cls:'n'},{key:'unallocated',label:'Chưa phân bổ',cls:'n'},{key:'cases',label:'Số case',cls:'n'},{key:'bank_ref',label:'Tham chiếu'},{key:'note',label:'Ghi chú'},{key:'files',label:'Chứng từ'}])
const allocCols=useMyColumns('ds.receipts.allocations',[{key:'order',label:'Mã đơn',required:true},{key:'campaign',label:'Chiến dịch'},{key:'publisher',label:'Publisher'},{key:'paid_on',label:'Ngày'},{key:'amount',label:'Số tiền',cls:'n'},{key:'note',label:'Ghi chú'}])
const pickCols=useMyColumns('ds.receipts.pick',[{key:'order',label:'Mã đơn',required:true},{key:'campaign',label:'Chiến dịch'},{key:'sale',label:'Sale'},{key:'approved_at',label:'Ngày duyệt'},{key:'owed',label:'Phải trả',cls:'n'},{key:'got',label:'Đã trả',cls:'n'},{key:'left',label:'Còn lại',cls:'n'},{key:'spread',label:'Phân bổ lần này',cls:'n',required:true}])
</script>

<template>
  <div class="bi-page bi-receipts">


    <section class="v">
      <header class="v-h"><h4>Các khoản tiền về · {{ filtered.length }} khoản · {{ full(totals.amount) }} đ<template v-if="totals.left"> · chưa phân bổ {{ full(totals.left) }} đ</template></h4><BiColumns :cols="receiptCols"/><button type="button" class="pay-btn" @click="showForm=true"><Plus :size="14"/> Ghi nhận tiền về</button></header>
      <div class="bi-document-filters"><input v-model="search" type="search" aria-label="Tìm khoản tiền về" placeholder="Tìm đối tác, tham chiếu, ghi chú"/><BiSelect v-model="state" label="Phân bổ tiền về" placeholder="Mọi khoản tiền" clearable :options="[{value:'open',label:'Còn chưa phân bổ'},{value:'done',label:'Đã phân bổ hết'}]"/></div>
      <BiSkeleton v-if="receipts.isPending.value" /><p v-else-if="receipts.isError.value" role="alert" class="bi-notice is-error">{{(receipts.error.value as Error).message}}</p>
      <div v-else class="v-scroll" style="max-height: 420px">
        <table class="v-table v-table--sticky">
          <thead><tr><th v-for="c in receiptCols.shown" :key="c.key" :class="c.cls">{{c.label}}</th><th /></tr></thead>
          <tbody>
            <tr v-for="r in shown" :key="r.id" class="row-click" :class="{picked:selected===r.id}" tabindex="0" @click="selected=r.id" @keydown.enter="selected=r.id">
              <template v-for="c in receiptCols.shown" :key="c.key">
              <td v-if="c.key==='received_on'">{{ day(r.received_on) }}</td>
              <td v-else-if="c.key==='partner'">{{ r.partner }}</td>
              <td v-else-if="c.key==='amount'" class="n">{{ full(r.amount) }}</td>
              <td v-else-if="c.key==='vat_amount'" class="n">{{full(r.vat_amount||0)}}</td>
              <td v-else-if="c.key==='net_amount'" class="n">{{full(r.net_amount??r.amount)}}</td>
              <td v-else-if="c.key==='allocated'" class="n">{{ full(r.allocated) }}</td>
              <td v-else-if="c.key==='unallocated'" class="n" :class="{ left: r.unallocated > 0 }">{{ full(r.unallocated) }}</td>
              <td v-else-if="c.key==='cases'" class="n">{{ r.cases }}</td>
              <td v-else-if="c.key==='bank_ref'">{{ r.bank_ref }}</td>
              <td v-else-if="c.key==='note'" class="note">{{ r.note }}</td>
              <td v-else-if="c.key==='files'" class="files" @click.stop>
                <a v-for="f in r.files ?? []" :key="f.id" :href="fileUrl(f.id)" target="_blank" rel="noopener" :title="f.name"><Paperclip :size="13" />{{ f.name }}</a>
                <label class="add" title="Thêm chứng từ">+<input type="file" accept=".pdf,.png,.jpg,.jpeg,.webp,.xlsx,.docx" @change="attach(r, $event)" /></label>
              </td>
              </template>
              <td class="acts" @click.stop><button type="button" class="link-btn" :aria-label="`Xem chi tiết ${r.bank_ref||r.partner}`" @click="selected=r.id">Chi tiết</button>
                <button v-if="r.unallocated > 0" type="button" title="Phân bổ phần còn lại vào case cũ nhất" @click="spreadRest(r)"><Wand2 :size="14" /></button>
                <button type="button" class="del" :aria-label="`Xóa khoản ${r.partner}`" @click="remove(r)"><Trash2 :size="14" /></button>
              </td>
            </tr>
            <tr v-if="!filtered.length"><td :colspan="receiptCols.colspan(1)" class="v-empty">Không có khoản tiền về khớp bộ lọc.</td></tr>
          </tbody>
        </table>
      </div>
      <BiPager v-if="!receipts.isPending.value&&!receipts.isError.value" v-model:page="page" v-model:size="size" :total="filtered.length" label="khoản tiền"/>
    </section>
    <!-- Chi tiết tiền về: popup rộng (owner, 2026-11-03) -->
    <BiDialog v-if="receipt" wide :title="`Chi tiết tiền về · ${receipt.partner} · ${day(receipt.received_on)}`" :sub="receipt.bank_ref||'Chưa có tham chiếu'" @close="selected=''">
    <div class="bi-receipt-detail">
      <p class="bi-muted">Tiền về {{full(receipt.amount)}} đ · VAT {{full(receipt.vat_amount||0)}} đ · đã phân bổ {{full(receipt.allocated)}} đ · chưa phân bổ {{full(receipt.unallocated)}} đ</p>
      <div class="bi-document-filters"><input v-model="allocationSearch" type="search" aria-label="Tìm case đã phân bổ" placeholder="Tìm đơn, chiến dịch, Publisher"/><button type="button" class="link-btn" :disabled="allocations.isFetching.value||allocations.isError.value" @click="exportAllocations">Xuất các case đã lọc</button><BiColumns :cols="allocCols"/></div>
      <BiSkeleton v-if="allocations.isPending.value" /><p v-else-if="allocations.isError.value" class="bi-notice is-error" role="alert">{{(allocations.error.value as Error).message}}</p>
      <template v-else><div class="v-scroll"><table class="v-table">
<thead><tr><th v-for="c in allocCols.shown" :key="c.key" :class="c.cls">{{c.label}}</th></tr></thead>
<tbody>
<tr v-for="a in shownAllocations" :key="a.id"><template v-for="c in allocCols.shown" :key="c.key">
<td v-if="c.key==='order'">{{a.order||a.conversion_id}}</td>
<td v-else-if="c.key==='campaign'">{{a.campaign_code}}</td>
<td v-else-if="c.key==='publisher'">{{a.publisher||'Chưa gán Publisher'}}</td>
<td v-else-if="c.key==='paid_on'">{{day(a.paid_on)}}</td>
<td v-else-if="c.key==='amount'" class="n">{{full(a.amount)}}</td>
<td v-else-if="c.key==='note'">{{a.note}}</td>
</template></tr>
<tr v-if="!shownAllocations.length"><td :colspan="allocCols.colspan()" class="v-empty">Không có phân bổ khớp bộ lọc.</td></tr>
</tbody></table></div><BiPager v-model:page="allocationPage" v-model:size="allocationSize" :total="filteredAllocations.length" label="phân bổ"/></template>
          <h4 class="rh-title">Lịch sử xử lý</h4>
      <p v-if="receiptHistory.isError.value" class="bi-notice is-error" role="alert">{{(receiptHistory.error.value as Error).message}}</p>
      <p v-else-if="receiptHistory.data.value&&!receiptHistory.data.value.data.length" class="bi-muted">Khoản này ghi nhận trước khi có lịch sử; chưa có bước nào được ghi.</p>
      <ol v-else class="rh"><li v-for="(h,i) in receiptHistory.data.value?.data??[]" :key="i"><b>{{h.label}}</b><span class="bi-muted">{{stepWhen(h.at)}}<template v-if="h.by"> · {{h.by}}</template><template v-if="h.detail"> · {{h.detail}}</template></span></li></ol>
    </div>
    </BiDialog>
    <BiDialog v-if="showForm" wide title="Ghi nhận tiền về (báo có)" sub="Khoản đối tác chuyển vào tài khoản công ty, không qua biên bản: chọn đối tác, số tiền, ngày, mã giao dịch rồi phân bổ vào case." :busy="saving" @close="showForm=false">
     <div class="bi-receipt-form">
      <div class="frm">
        <label>Đối tác<BiSelect v-model="form.partner" label="Đối tác tiền về" placeholder="Chọn đối tác" :options="(partners.data.value?.data||[]).map(p=>({value:p.id,label:p.name}))"/></label>
        <label>Số tiền về (đ)<input v-model="form.amount" v-money inputmode="numeric" placeholder="VD: 25.000.000" @blur="formatMoney('amount')" /></label>
        <label>Trong đó VAT (đ)<input v-model="form.vat" v-money inputmode="numeric" placeholder="0 nếu không có VAT" @blur="formatMoney('vat')"/></label><label>Tiền phân bổ case (chưa VAT)<input :value="full(budget)" disabled/></label>
        <label>Ngày tiền về<input v-model="form.day" type="date" :max="today()" /></label>
        <label>Số tham chiếu ngân hàng<input v-model="form.ref" maxlength="80" placeholder="Mã giao dịch / số báo có" /></label>
        <label class="wide">Ghi chú<input v-model="form.note" maxlength="300" placeholder="VD: FE tạm ứng 3% tuần 4 tháng 10" /></label>
        <label class="wide">Chứng từ (sao kê, báo có — PDF / ảnh / Excel)<input ref="fileInput" type="file" accept=".pdf,.png,.jpg,.jpeg,.webp,.xlsx,.docx" @change="file = ($event.target as HTMLInputElement).files?.[0] ?? null" /></label>
      </div>
      <div v-if="form.partner" class="frm-mode">
        <label><input v-model="form.mode" type="radio" value="auto" /> Tự phân bổ vào case cũ nhất</label>
        <label><input v-model="form.mode" type="radio" value="pick" /> Tự chọn case và số tiền</label>
        <span class="frm-sum">Đối tác đang nợ <b>{{ full(owing) }} đ</b> ({{ cases.length }} case) · phân bổ <b>{{ full(spread) }} đ</b> · chưa phân bổ <b :class="{ warn: budget - spread > 0 }">{{ full(Math.max(budget - spread, 0)) }} đ</b></span>
        <BiColumns :cols="pickCols"/>
      </div>
      <BiSkeleton v-if="form.partner&&open.isPending.value" /><p v-if="form.partner&&open.isError.value" class="bi-notice is-error" role="alert">Không tải được case còn nợ. Vui lòng làm mới trước khi ghi nhận.</p><div v-if="form.partner&&!open.isPending.value&&!open.isError.value" class="v-scroll" style="max-height: 360px">
        <table class="v-table v-table--sticky">
          <thead><tr><th v-if="form.mode === 'pick'" class="chk" /><th v-for="c in pickCols.shown" :key="c.key" :class="c.cls">{{c.label}}</th></tr></thead>
          <tbody>
            <tr v-for="r in cases" :key="r.id" :class="{ picked: form.mode === 'pick' ? picked.has(r.id) : preview.has(r.id) }">
              <td v-if="form.mode === 'pick'" class="chk"><input type="checkbox" :checked="picked.has(r.id)" :aria-label="`Chọn ${r.order}`" @change="toggle(r)" /></td>
              <template v-for="c in pickCols.shown" :key="c.key">
              <td v-if="c.key==='order'">{{ r.order || r.id.slice(0, 8) }}</td>
              <td v-else-if="c.key==='campaign'">{{ r.campaign_code }}</td>
              <td v-else-if="c.key==='sale'">{{ r.sale_name }}</td>
              <td v-else-if="c.key==='approved_at'">{{ day(r.approved_at) }}</td>
              <td v-else-if="c.key==='owed'" class="n">{{ full(r.partner_owed ?? 0) }}</td>
              <td v-else-if="c.key==='got'" class="n">{{ full(r.partner_got ?? 0) }}</td>
              <td v-else-if="c.key==='left'" class="n left">{{ full(r.partner_left ?? 0) }}</td>
              <td v-else-if="c.key==='spread'" class="n">
                <input v-if="form.mode === 'pick' && picked.has(r.id)" v-money class="pay-amt" inputmode="numeric" :value="full(picked.get(r.id) || 0)" @change="setPick(r, ($event.target as HTMLInputElement).value)" />
                <template v-else-if="form.mode === 'auto' && preview.has(r.id)">{{ full(preview.get(r.id) || 0) }}</template>
              </td>
              </template>
            </tr>
            <tr v-if="!cases.length"><td :colspan="pickCols.colspan(form.mode === 'pick' ? 1 : 0)" class="v-empty">Đối tác này không còn case nào nợ trong dữ liệu đối soát.</td></tr>
          </tbody>
        </table>
      </div>
      <p v-if="parsed.error" class="bi-notice is-error" role="alert">{{parsed.error}}</p><p v-if="draft.dirty.value" class="bi-muted">Khoản tiền đang nhập chưa được ghi nhận.</p><div class="frm-act"><button type="button" class="pay-btn" :disabled="saving || !form.partner || !amount || !!parsed.error || open.isFetching.value || open.isError.value" @click="save">Ghi nhận tiền về</button></div>
     </div>
    </BiDialog>
  </div>
</template>

<style>.bi-receipts .acts .link-btn{display:inline-flex;width:auto;min-width:64px;white-space:nowrap;margin-right:8px}.bi-receipts .bi-receipt-form{scroll-margin-top:20px}.rh-title{margin:18px 0 10px;font-size:14px;font-weight:600;color:#252423!important}.rh{list-style:none;margin:0;padding:0 0 0 14px;border-left:2px solid #E1DFDD;display:grid;gap:12px}.rh li{position:relative;display:grid;gap:2px;font-size:13px}.rh li::before{content:"";position:absolute;left:-20px;top:4px;width:10px;height:10px;border-radius:50%;background:#107C10;box-shadow:0 0 0 2px #fff}.rh b{color:#107C10;font-weight:600}.row-click{cursor:pointer}
</style>
