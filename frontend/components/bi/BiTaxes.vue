<script setup lang="ts">
import {useQuery} from '@tanstack/vue-query'
import BiSelect from './BiSelect.vue'
import BiPager from './BiPager.vue'
import BiColumns from './BiColumns.vue'
import {useMyColumns} from '~/composables/useMyColumns'
import {api} from '~/lib/api/client'
import {full,monthLabel,saveXlsx} from '~/lib/bi'
import {toast} from '~/stores/toast'
type Person={publisher_id:string;name:string;code:string;gross:number;planned_tax:number;paid_gross:number;withheld_tax:number;paid_net:number}
type Invoice={id:string;partner:string;period:string;invoice_no:string;tax_base:number;vat_amount:number;invoice_total:number;status:string;vat_rate_bps:number}
const owner=useBiOwner(),months=Array.from({length:36},(_,i)=>{const d=new Date();d.setDate(1);d.setMonth(d.getMonth()-i);return `${d.getFullYear()}-${String(d.getMonth()+1).padStart(2,'0')}`}),from=ref(months[2]!),to=ref(months[0]!)
watch(from,v=>{if(v>to.value)to.value=v});watch(to,v=>{if(v<from.value)from.value=v})
const query=useQuery({queryKey:computed(()=>['/api/v1/tenant/finance/taxes',owner.value,from.value,to.value]),queryFn:()=>api<{data:{personal:Person[];vat:Invoice[];receipt_vat:number}}>(`/api/v1/tenant/finance/taxes?from=${from.value}&to=${to.value}`)})
const vatSearch=ref(''),vatState=ref(''),statusLabel:Record<string,string>={draft:'Nháp',sent:'Đã gửi đối tác',confirmed:'Đối tác xác nhận',locked:'Đã chốt'}
const search=ref(''),page=ref(1),size=ref(50),invoicesPage=ref(1),invoicesSize=ref(25)
const people=computed(()=>(query.data.value?.data.personal||[]).filter(p=>`${p.name} ${p.code}`.toLowerCase().includes(search.value.toLowerCase())))
const shown=computed(()=>people.value.slice((page.value-1)*size.value,page.value*size.value)),invoices=computed(()=>(query.data.value?.data.vat||[]).filter(i=>(!vatState.value||i.status===vatState.value)&&`${i.partner} ${i.invoice_no}`.toLocaleLowerCase('vi').includes(vatSearch.value.toLocaleLowerCase('vi')))),shownInvoices=computed(()=>invoices.value.slice((invoicesPage.value-1)*invoicesSize.value,invoicesPage.value*invoicesSize.value))
watch([from,to,search,size],()=>page.value=1)
watch([from,to,vatSearch,vatState,invoicesSize],()=>invoicesPage.value=1)
watch(people,rows=>page.value=Math.min(page.value,Math.max(1,Math.ceil(rows.length/size.value))))
watch(invoices,rows=>invoicesPage.value=Math.min(invoicesPage.value,Math.max(1,Math.ceil(rows.length/invoicesSize.value))))
const confirmedVAT=computed(()=>invoices.value.filter(i=>i.status==='confirmed'||i.status==='locked').reduce((n,i)=>n+i.vat_amount,0))
const totals=computed(()=>people.value.reduce((n,p)=>({gross:n.gross+p.gross,planned:n.planned+p.planned_tax,withheld:n.withheld+p.withheld_tax,net:n.net+p.paid_net}),{gross:0,planned:0,withheld:0,net:0}))
// Columns each person picks for themselves (owner, 2026-11-07: "làm tất cả các modules"). Excel export stays full.
const vatCols=useMyColumns('ds.taxes.vat',[{key:'period',label:'Kỳ'},{key:'partner',label:'Đối tác',required:true},{key:'invoice_no',label:'Hóa đơn'},{key:'tax_base',label:'Trước VAT',cls:'n'},{key:'vat_rate',label:'VAT (%)',cls:'n'},{key:'vat_amount',label:'Tiền VAT',cls:'n'},{key:'invoice_total',label:'Tổng gồm VAT',cls:'n'},{key:'status',label:'Trạng thái'}])
const pitCols=useMyColumns('ds.taxes.pit',[{key:'code',label:'Mã'},{key:'name',label:'Publisher',required:true},{key:'gross',label:'Hoa hồng kỳ',cls:'n'},{key:'planned_tax',label:'TNCN theo bảng hoa hồng',cls:'n'},{key:'paid_gross',label:'Đã chi trước thuế',cls:'n'},{key:'withheld_tax',label:'TNCN thực khấu trừ',cls:'n'},{key:'paid_net',label:'Thực nhận',cls:'n'}])
async function exportTax(){try{await saveXlsx(`tncn-${from.value}-${to.value}`,['Mã Publisher','Tên','Hoa hồng kỳ','TNCN theo bảng hoa hồng','Đã chi trước thuế','TNCN thực khấu trừ','Thực nhận'],people.value.map(p=>[p.code,p.name,p.gross,p.planned_tax,p.paid_gross,p.withheld_tax,p.paid_net]))}catch(e){toast({tone:'error',title:(e as Error).message})}}
async function exportVAT(){try{await saveXlsx(`vat-${from.value}-${to.value}`,['Kỳ','Đối tác','Số hóa đơn','Tiền trước VAT','VAT','Tổng gồm VAT','VAT (%)','Trạng thái'],invoices.value.map(i=>[i.period,i.partner,i.invoice_no,i.tax_base,i.vat_amount,i.invoice_total,i.vat_rate_bps/100,statusLabel[i.status]||i.status]))}catch(e){toast({tone:'error',title:(e as Error).message})}}
</script>
<template><div class="bi-page bi-split"><section class="v"><header class="v-h"><h4>Thuế GTGT / VAT và TNCN</h4><div class="frm-inline"><BiSelect v-model="from" label="Thuế từ tháng" :options="months.map(m=>({value:m,label:monthLabel(m)}))"/><BiSelect v-model="to" label="Thuế đến tháng" :options="months.map(m=>({value:m,label:monthLabel(m)}))"/></div></header><p v-if="query.isError.value" role="alert" class="v-empty">{{(query.error.value as Error).message}}</p><p v-if="query.isPending.value" role="status" class="v-empty">Đang tải bảng thuế…</p><div v-if="query.data.value&&!query.isError.value" class="bi-tax-summary"><article><span>VAT biên bản đã xác nhận / chốt (đã lọc)</span><b>{{full(confirmedVAT)}} đ</b></article><article><span>VAT đã ghi trên tiền về trong kỳ</span><b>{{full(query.data.value?.data.receipt_vat||0)}} đ</b></article><article><span>TNCN theo bảng hoa hồng của kỳ</span><b>{{full(totals.planned)}} đ</b></article><article><span>TNCN thực khấu trừ khi đã chi trong kỳ</span><b>{{full(totals.withheld)}} đ</b></article></div><p class="bi-tax-note">VAT lọc theo kỳ biên bản, không phải ngày hóa đơn. Bản nháp và bản đã gửi vẫn hiện trong bảng nhưng chưa cộng vào tổng VAT xác nhận. VAT tính theo thuế suất bạn nhập trên từng biên bản; tiền VAT ghi ở khoản tiền về được tách khỏi phân bổ case. TNCN lấy từ bảng hoa hồng đã nạp và giao dịch rút tiền đã chi. Kỳ hoa hồng và ngày chi trả có thể khác nhau; không cộng hai cột TNCN thành một khoản thuế.</p></section>
<section v-if="query.data.value&&!query.isError.value" class="v"><header class="v-h"><h4>VAT theo biên bản / hóa đơn · {{invoices.length}}</h4><BiColumns :cols="vatCols"/><button type="button" class="link-btn" :disabled="query.isFetching.value" @click="exportVAT">Xuất bảng VAT</button></header><div class="bi-document-filters"><input v-model="vatSearch" type="search" aria-label="Tìm hóa đơn VAT" placeholder="Tìm đối tác hoặc số hóa đơn"/><BiSelect v-model="vatState" label="Trạng thái hóa đơn" placeholder="Mọi trạng thái" clearable :options="Object.entries(statusLabel).map(([value,label])=>({value,label}))"/></div><div class="v-scroll"><table class="v-table">
<thead><tr><th v-for="c in vatCols.shown" :key="c.key" :class="c.cls">{{c.label}}</th></tr></thead>
<tbody>
<tr v-for="i in shownInvoices" :key="i.id"><template v-for="c in vatCols.shown" :key="c.key">
<td v-if="c.key==='period'">{{monthLabel(i.period)}}</td>
<td v-else-if="c.key==='partner'">{{i.partner}}</td>
<td v-else-if="c.key==='invoice_no'">{{i.invoice_no||'—'}}</td>
<td v-else-if="c.key==='tax_base'" class="n">{{full(i.tax_base)}}</td>
<td v-else-if="c.key==='vat_rate'" class="n">{{i.vat_rate_bps/100}}</td>
<td v-else-if="c.key==='vat_amount'" class="n">{{full(i.vat_amount)}}</td>
<td v-else-if="c.key==='invoice_total'" class="n">{{full(i.invoice_total)}}</td>
<td v-else-if="c.key==='status'">{{statusLabel[i.status]||i.status}}</td>
</template></tr>
<tr v-if="!shownInvoices.length"><td :colspan="vatCols.colspan()" class="v-empty">Không có hóa đơn khớp kỳ và bộ lọc.</td></tr>
</tbody></table></div><BiPager v-model:page="invoicesPage" v-model:size="invoicesSize" :total="invoices.length" label="hóa đơn"/></section>
<section v-if="query.data.value&&!query.isError.value" class="v"><header class="v-h"><h4>TNCN theo Publisher · {{people.length}}</h4><span style="display:flex;align-items:center;gap:8px"><input v-model="search" type="search" aria-label="Tìm Publisher trong bảng thuế" placeholder="Tìm mã hoặc tên Publisher"/><BiColumns :cols="pitCols"/><button type="button" class="link-btn" :disabled="query.isFetching.value" @click="exportTax">Xuất bảng TNCN</button></span></header><div class="v-scroll"><table class="v-table">
<thead><tr><th v-for="c in pitCols.shown" :key="c.key" :class="c.cls">{{c.label}}</th></tr></thead>
<tbody>
<tr v-for="p in shown" :key="p.publisher_id"><template v-for="c in pitCols.shown" :key="c.key">
<td v-if="c.key==='code'">{{p.code}}</td>
<td v-else-if="c.key==='name'">{{p.name}}</td>
<td v-else-if="c.key==='gross'" class="n">{{full(p.gross)}}</td>
<td v-else-if="c.key==='planned_tax'" class="n">{{full(p.planned_tax)}}</td>
<td v-else-if="c.key==='paid_gross'" class="n">{{full(p.paid_gross)}}</td>
<td v-else-if="c.key==='withheld_tax'" class="n">{{full(p.withheld_tax)}}</td>
<td v-else-if="c.key==='paid_net'" class="n">{{full(p.paid_net)}}</td>
</template></tr>
<tr v-if="!shown.length"><td :colspan="pitCols.colspan()" class="v-empty">Chưa có số liệu TNCN khớp kỳ và bộ lọc.</td></tr>
</tbody></table></div><BiPager v-model:page="page" v-model:size="size" :total="people.length" label="Publisher"/></section></div></template>
<style>.bi-tax-summary{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:15px;padding:18px}.bi-tax-summary article{display:grid;gap:10px;background:#f3f2f1;padding:15px}.bi-tax-summary b{font-size:22px}@media(max-width:1000px){.bi-tax-summary{grid-template-columns:repeat(2,minmax(0,1fr))}}.bi-tax-note{padding:0 18px 18px;line-height:1.7;color:#605e5c}</style>
