<script setup lang="ts">
import { ChevronLeft, ChevronRight, Columns3, Download, RefreshCw, RotateCcw, Search, ShieldCheck } from 'lucide-vue-next'
import BiSlicer from '~/components/bi/BiSlicer.vue'
import { full, day, monthLabel, type BiRow } from '~/lib/bi'
import { commissionLabels as paymentLabels, commissionState as payment, exportReconciliation } from '~/lib/reconciliation'
import { statusColorHex } from '~/composables/useOrderStatuses'
import { fold } from '~/lib/fold'
import { toast } from '~/stores/toast'
import { useMyColumns, type ColDef, type MyColumns } from '~/composables/useMyColumns'
definePageMeta({layout:'tenant',middleware:['tenant']})
useHead({title:'Đối soát · Tài chính'})
const {owner,canRead,period,from,to,months,parameters,query,data}=useReconciliation()
const all=computed(()=>data.value?.rows||[])
const catalog=computed(()=>data.value?.projects||[])
const wide=computed(()=>data.value?.role==='admin'||data.value?.role==='am'||data.value?.role==='tl')
type Dim='project'|'campaign'|'partner'|'sale'|'lead_status'|'payment'
const selected=reactive<Record<Dim,string[]>>({project:[],campaign:[],partner:[],sale:[],lead_status:[],payment:[]})
const search=ref(''),page=ref(1),pageSize=50
const dims=computed(()=>[
 {key:'project' as Dim,label:'Dự án',value:(r:BiRow)=>r.project_id},
 {key:'campaign' as Dim,label:'Chiến dịch',value:(r:BiRow)=>r.campaign_code},
 {key:'partner' as Dim,label:'Đối tác',value:(r:BiRow)=>r.partner||'(Trống)'},
 ...(wide.value?[{key:'sale' as Dim,label:'Thành viên',value:(r:BiRow)=>r.sale_name||'(Trống)'}]:[]),
 {key:'lead_status' as Dim,label:'Trạng thái lead',value:(r:BiRow)=>r.status_label||'Đã duyệt'},
 {key:'payment' as Dim,label:'Thanh toán hoa hồng',value:(r:BiRow)=>payment(r)},
])
function match(row:BiRow,skip?:Dim){return dims.value.every(d=>d.key===skip||!selected[d.key].length||selected[d.key].includes(d.value(row)))}
function options(key:Dim){
 const dim=dims.value.find(d=>d.key===key)!,counts=new Map<string,number>()
 for(const row of all.value.filter(r=>match(r,key))){const value=dim.value(row);counts.set(value,(counts.get(value)||0)+1)}
 if(key==='campaign')return (data.value?.campaigns||[]).map(c=>({value:c.code,label:`${c.code} — ${c.name}`,count:counts.get(c.code)||0}))
 if(key==='project')return catalog.value.map(p=>({value:p.id,label:p.name,count:counts.get(p.id)||0}))
 const values=[...new Set(all.value.map(dim.value))]
 return values.map(value=>({value,label:key==='payment'?paymentLabels[value as keyof typeof paymentLabels]:value,count:counts.get(value)||0})).sort((a,b)=>a.label.localeCompare(b.label,'vi'))
}
const rows=computed(()=>all.value.filter(r=>match(r)&&(!search.value.trim()||fold(`${r.order} ${r.project_name} ${r.campaign_code} ${r.campaign_name} ${r.sale_name}`).includes(fold(search.value.trim())))))
const totals=computed(()=>rows.value.reduce((n,r)=>({commission:n.commission+r.mine_total,paid:n.paid+r.mine_paid,unpaid:n.unpaid+(r.mine_unpaid??Math.max(r.mine_total-r.mine_paid,0))}),{commission:0,paid:0,unpaid:0}))
const projectRows=computed(()=>catalog.value.filter(p=>!selected.project.length||selected.project.includes(p.id)).map(p=>{
 const leads=rows.value.filter(r=>r.project_id===p.id)
 return {...p,count:leads.length,total:leads.reduce((n,r)=>n+r.mine_total,0),paid:leads.reduce((n,r)=>n+r.mine_paid,0),unpaid:leads.reduce((n,r)=>n+(r.mine_unpaid??Math.max(r.mine_total-r.mine_paid,0)),0)}
}))
const anyFilter=computed(()=>!!search.value||Object.values(selected).some(values=>values.length))
function reset(){Object.keys(selected).forEach(k=>selected[k as Dim]=[]);search.value=''}
watch(owner,reset)
watch([rows,from,to],()=>page.value=1)
const pages=computed(()=>Math.max(1,Math.ceil(rows.value.length/pageSize)))
const visible=computed(()=>rows.value.slice((page.value-1)*pageSize,page.value*pageSize))
const monthOptions=computed(()=>months.value.map(value=>({value,label:monthLabel(value)})))
const exporting=ref(false)
// Personal columns (owner, 2026-11-07: "làm tất cả các modules"): each person picks which columns of both tables
// show and in what order, saved for their own account. Behind the release item doi_soat_cot: off = default columns
// (a saved choice is ignored) and no Cột button. Excel export is unchanged.
const {feature}=useFeatures()
const colsOn=computed(()=>feature('doi_soat_cot'))
const projectCols=useMyColumns('hub.doisoat.projects',[
 {key:'project',label:'Dự án',required:true},
 {key:'partner',label:'Đối tác'},
 {key:'count',label:'Lead đã duyệt',cls:'num'},
 {key:'total',label:'Hoa hồng',cls:'num'},
 {key:'paid',label:'Đã thanh toán',cls:'num'},
 {key:'unpaid',label:'Chưa thanh toán',cls:'num'},
])
const leadCols=useMyColumns('hub.doisoat.leads',():ColDef[]=>[
 {key:'order',label:'Mã lead / đơn',cls:'reconcile-code',required:true},
 {key:'project',label:'Dự án'},
 {key:'campaign',label:'Chiến dịch'},
 {key:'partner',label:'Đối tác'},
 {key:'sale',label:'Thành viên',show:wide.value},
 {key:'approved',label:'Ngày duyệt'},
 {key:'lead_status',label:'Trạng thái lead'},
 {key:'total',label:'Hoa hồng',cls:'num'},
 {key:'paid',label:'Đã thanh toán',cls:'num'},
 {key:'unpaid',label:'Chưa thanh toán',cls:'num'},
 {key:'payment',label:'Thanh toán hoa hồng'},
])
function shownOf(c:MyColumns){return colsOn.value?c.shown:c.defaults.filter(d=>d.on)}
const projectShown=computed(()=>shownOf(projectCols))
const leadShown=computed(()=>shownOf(leadCols))
async function exportReport(){
 exporting.value=true
 try{await exportReconciliation(parameters.value,rows.value,selected.project,dims.value.map(d=>`${d.label}: ${selected[d.key].length?selected[d.key].map(v=>options(d.key).find(o=>o.value===v)?.label||v).join(', '):'Tất cả'}`).concat(`Tìm kiếm: ${search.value||'Không'}`))}
 catch(err){toast({tone:'error',title:(err as Error).message})}finally{exporting.value=false}
}
</script>
<template>
 <main class="reconcile-view">
  <header class="reconcile-head"><div><span class="reconcile-eyebrow">TÀI CHÍNH</span><h1>Đối soát</h1><p>Lead đã duyệt và tình trạng thanh toán hoa hồng trong phạm vi tài khoản của bạn.</p></div><div class="reconcile-actions"><button type="button" class="reconcile-button" :disabled="!canRead||query.isFetching.value||query.isError.value||exporting||!data" @click="exportReport"><Download :size="14"/>Xuất báo cáo đối soát</button><button type="button" class="reconcile-button" :disabled="!canRead||query.isFetching.value" @click="query.refetch()"><RefreshCw :size="14"/>Làm mới</button></div></header>
  <section class="reconcile-filters" aria-label="Bộ lọc đối soát">
   <BiSlicer label="Kỳ báo cáo" :model-value="[period]" :multiple="false" :clearable="false" :options="[{value:'all',label:'Tất cả thời gian'},{value:'months',label:'Theo tháng duyệt'}]" @update:model-value="period=$event[0]||period"/>
   <BiSlicer v-if="period==='months'" label="Từ tháng duyệt" :options="monthOptions" :model-value="[from]" :multiple="false" :clearable="false" @update:model-value="from=$event[0]||from"/>
   <BiSlicer v-if="period==='months'" label="Đến tháng duyệt" :options="monthOptions" :model-value="[to]" :multiple="false" :clearable="false" @update:model-value="to=$event[0]||to"/>
   <BiSlicer v-for="dim in dims" :key="dim.key" v-model="selected[dim.key]" :label="dim.label" :options="options(dim.key)"/>
   <button type="button" class="reconcile-button reconcile-clear" :disabled="!anyFilter" @click="reset"><RotateCcw :size="14"/>Xóa bộ lọc</button>
  </section>
  <p v-if="!canRead" class="reconcile-message" role="alert">Bạn chưa được cấp quyền Xem Đối soát. Liên hệ quản trị viên để cấp quyền trong Phân quyền.</p>
  <p v-else-if="query.isError.value" class="reconcile-message" role="alert">{{(query.error.value as Error)?.message||'Chưa tải được dữ liệu đối soát.'}}</p>
  <p v-else-if="query.isPending.value" class="reconcile-message" role="status">Đang tải lead đã duyệt…</p>
  <template v-else-if="data">
   <p v-if="query.isFetching.value" class="reconcile-note" role="status">Đang cập nhật kỳ báo cáo… Số liệu trước đó được giữ trong lúc tải.</p>
   <section class="reconcile-totals" aria-label="Tổng hợp đối soát"><article><span>Lead đã duyệt</span><b>{{full(rows.length)}}</b><small>Theo bộ lọc hiện tại</small></article><article><span>Tổng hoa hồng</span><b>{{full(totals.commission)}} <small>đ</small></b></article><article><span>Đã thanh toán</span><b class="reconcile-paid">{{full(totals.paid)}} <small>đ</small></b></article><article><span>Chưa thanh toán</span><b class="reconcile-unpaid">{{full(totals.unpaid)}} <small>đ</small></b></article></section>
   <section class="reconcile-records reconcile-projects"><header><h2>Tổng hợp {{projectRows.length}} dự án</h2><div class="reconcile-tools"><span>Hiện cả dự án chưa có lead được duyệt trong kỳ</span><button v-if="colsOn" type="button" class="reconcile-button" title="Chọn cột hiển thị" @click="projectCols.open=true"><Columns3 :size="14"/>Cột</button></div></header><div class="reconcile-table-scroll"><table>
    <thead><tr><th v-for="c in projectShown" :key="c.key" :class="c.cls">{{c.label}}</th></tr></thead>
    <tbody><tr v-for="project in projectRows" :key="project.id"><template v-for="c in projectShown" :key="c.key">
     <td v-if="c.key==='project'">{{project.name}}</td>
     <td v-else-if="c.key==='partner'">{{project.partner||'—'}}</td>
     <td v-else-if="c.key==='count'" class="num">{{full(project.count)}}</td>
     <td v-else-if="c.key==='total'" class="num">{{full(project.total)}} đ</td>
     <td v-else-if="c.key==='paid'" class="num">{{full(project.paid)}} đ</td>
     <td v-else-if="c.key==='unpaid'" class="num">{{full(project.unpaid)}} đ</td>
    </template></tr></tbody></table></div></section>
   <section class="reconcile-records reconcile-leads"><header><h2>Danh sách lead đã duyệt <span>{{full(rows.length)}}</span></h2><div class="reconcile-tools"><label class="reconcile-search"><Search :size="14"/><input v-model="search" type="search" aria-label="Tìm lead đối soát" placeholder="Tìm mã lead, chiến dịch, thành viên"/></label><button v-if="colsOn" type="button" class="reconcile-button" title="Chọn cột hiển thị" @click="leadCols.open=true"><Columns3 :size="14"/>Cột</button></div></header>
    <div class="reconcile-table-scroll" tabindex="0" role="region" aria-label="Danh sách lead đối soát"><table>
     <thead><tr><th v-for="c in leadShown" :key="c.key" :class="c.cls==='num'?'num':undefined">{{c.label}}</th></tr></thead>
     <tbody><tr v-for="row in visible" :key="row.id"><template v-for="c in leadShown" :key="c.key">
      <td v-if="c.key==='order'" class="reconcile-code">{{row.order||row.id}}</td>
      <td v-else-if="c.key==='project'">{{row.project_name}}</td>
      <td v-else-if="c.key==='campaign'" :title="row.campaign_name">{{row.campaign_code}}</td>
      <td v-else-if="c.key==='partner'">{{row.partner||'—'}}</td>
      <td v-else-if="c.key==='sale'">{{row.sale_name||'—'}}</td>
      <td v-else-if="c.key==='approved'">{{day(row.approved_at)}}</td>
      <td v-else-if="c.key==='lead_status'"><span class="reconcile-state" :style="{color:statusColorHex[row.status_color||'green'],background:(statusColorHex[row.status_color||'green']||'#107c41')+'20'}">{{row.status_label||'Đã duyệt'}}</span></td>
      <td v-else-if="c.key==='total'" class="num">{{full(row.mine_total)}} đ</td>
      <td v-else-if="c.key==='paid'" class="num">{{full(row.mine_paid)}} đ</td>
      <td v-else-if="c.key==='unpaid'" class="num">{{full(row.mine_unpaid??Math.max(row.mine_total-row.mine_paid,0))}} đ</td>
      <td v-else-if="c.key==='payment'"><span class="reconcile-state" :class="`state-${payment(row)}`">{{paymentLabels[payment(row)]}}</span></td>
     </template></tr><tr v-if="!visible.length"><td :colspan="leadShown.length" class="reconcile-empty">Không có lead đã duyệt phù hợp với bộ lọc.</td></tr></tbody></table></div>
    <footer><span>{{rows.length?(page-1)*pageSize+1:0}}–{{Math.min(page*pageSize,rows.length)}} / {{full(rows.length)}} lead</span><div><button type="button" :disabled="page<=1" aria-label="Trang trước" @click="page--"><ChevronLeft :size="16"/></button><span>{{page}} / {{pages}}</span><button type="button" :disabled="page>=pages" aria-label="Trang sau" @click="page++"><ChevronRight :size="16"/></button></div></footer>
   </section>
   <p class="reconcile-note"><ShieldCheck :size="13"/>Trạng thái thanh toán hoa hồng được lấy từ sổ chi hoa hồng. Trang này chỉ dùng để xem. Cập nhật: {{data.generated_at?new Date(data.generated_at).toLocaleString('vi-VN'):'—'}}.</p>
  </template>
 <ColumnChooser v-if="colsOn" v-model:open="projectCols.open" personal :columns="projectCols.choice" :chosen="projectCols.shown.map(c=>c.key)" :defaults="projectCols.defaults.filter(c=>c.on).map(c=>c.key)" @apply="projectCols.save($event.order,$event.hidden)" @reset="projectCols.reset()"/>
  <ColumnChooser v-if="colsOn" v-model:open="leadCols.open" personal :columns="leadCols.choice" :chosen="leadCols.shown.map(c=>c.key)" :defaults="leadCols.defaults.filter(c=>c.on).map(c=>c.key)" @apply="leadCols.save($event.order,$event.hidden)" @reset="leadCols.reset()"/>
 </main>
</template>
<style scoped>
.reconcile-actions{display:flex;gap:8px;flex-wrap:wrap}.reconcile-tools{display:flex;align-items:center;justify-content:flex-end;gap:8px;min-width:0;flex:0 1 auto}.reconcile-tools .reconcile-search{width:310px;max-width:100%}.reconcile-projects .reconcile-tools>span{font-size:11px;color:var(--hub-muted,#605e5c)}.reconcile-projects .reconcile-table-scroll{max-height:320px}.reconcile-projects header>span{font-size:11px;color:var(--hub-muted,#605e5c)}.reconcile-view{font:13px/1.5 "Segoe UI",Arial,sans-serif;color:var(--hub-text,#252423);min-width:0;display:grid;gap:20px;padding:8px 0 24px}.reconcile-head{display:flex;align-items:center;justify-content:space-between;gap:20px}.reconcile-eyebrow{font-size:10px;color:var(--hub-muted,#605e5c);letter-spacing:.12em}.reconcile-head h1{margin:4px 0 7px;font-size:26px;font-weight:600;letter-spacing:-.6px}.reconcile-head p{margin:0;color:var(--hub-muted,#605e5c);font-size:12px}.reconcile-button{display:inline-flex;align-items:center;justify-content:center;gap:6px;white-space:nowrap;min-height:32px;padding:6px 11px;border:1px solid var(--hub-line,#d2d0ce);border-radius:3px;background:var(--hub-card,#fff);color:inherit;font:inherit;font-size:12px;cursor:pointer}.reconcile-button:disabled{opacity:.4;cursor:default}.reconcile-filters{display:grid;grid-template-columns:repeat(auto-fit,minmax(155px,1fr));align-items:end;gap:14px;padding:17px;background:#fff;border:1px solid #e1dfdd;color:#252423}.reconcile-clear{color:#323130;border-color:#c8c6c4;background:#fff}.reconcile-totals{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:14px}.reconcile-totals article{padding:19px 21px;min-height:105px;border:1px solid var(--hub-line,#e1dfdd);background:var(--hub-card,#fff);display:flex;flex-direction:column;gap:7px}.reconcile-totals article>span{font-size:12px;color:var(--hub-muted,#605e5c)}.reconcile-totals b{font-size:25px;font-weight:600;letter-spacing:-.5px;line-height:1.5}.reconcile-totals small{font-size:10px;color:var(--hub-muted,#605e5c);font-weight:400;letter-spacing:0}.reconcile-paid{color:#107c41}.reconcile-unpaid{color:#a85b00}.reconcile-records{min-width:0;border:1px solid var(--hub-line,#e1dfdd);background:var(--hub-card,#fff)}.reconcile-records>header{display:flex;align-items:center;justify-content:space-between;gap:15px;padding:15px 17px}.reconcile-records h2{margin:0;font-size:14px;font-weight:600}.reconcile-records h2>span{margin-left:6px;color:var(--hub-muted,#605e5c);font-size:11px;font-weight:400}.reconcile-search{display:flex;align-items:center;gap:7px;border:1px solid var(--hub-line,#d2d0ce);padding:6px 9px;width:min(310px,45%);color:var(--hub-muted,#605e5c)}.reconcile-search input{min-width:0;width:100%;border:0;outline:0;background:transparent!important;color:var(--hub-text,#252423);font:inherit;font-size:11px;box-shadow:none!important;border:0!important;border-radius:0!important;padding:0!important;height:auto!important}.reconcile-table-scroll{overflow:auto;max-height:65vh;overscroll-behavior:contain;border-top:1px solid var(--hub-line,#e1dfdd)}.reconcile-table-scroll table{width:100%;border-collapse:collapse;white-space:nowrap;table-layout:auto;font-size:12px}.reconcile-table-scroll th{background:var(--hub-card,#fff);position:sticky;top:0;z-index:1;font-weight:600;border-bottom:1px solid var(--hub-line,#c8c6c4);padding:12px;text-align:left}.reconcile-table-scroll td{padding:13px 12px;border-bottom:1px solid var(--hub-line,#edebe9)}.reconcile-table-scroll .num{text-align:right;font-variant-numeric:tabular-nums}.reconcile-table-scroll tbody tr:hover{background:color-mix(in srgb,var(--hub-accent,#118dff) 4%,transparent)}.reconcile-code{font-family:ui-monospace,monospace;font-size:11px}.reconcile-state{display:inline-block;font-size:11px;padding:3px 7px;border-radius:3px;background:#f3f2f1;color:#605e5c}.state-paid,.state-approved{background:#dff6dd;color:#107c41}.state-partial{background:#fff4ce;color:#8a4b00}.state-unpaid{background:#fce4d6;color:#a4262c}.reconcile-empty{text-align:center;padding:36px!important;color:var(--hub-muted,#605e5c)}.reconcile-records>footer{display:flex;align-items:center;justify-content:space-between;gap:10px;padding:11px 17px;font-size:11px;color:var(--hub-muted,#605e5c)}.reconcile-records>footer>div{display:flex;align-items:center;gap:12px}.reconcile-records>footer button{display:grid;place-items:center;width:28px;height:28px;border:1px solid var(--hub-line,#e1dfdd);background:transparent;color:inherit;cursor:pointer}.reconcile-records>footer button:disabled{opacity:.3}.reconcile-note{display:flex;gap:7px;align-items:center;margin:0;color:var(--hub-muted,#605e5c);font-size:11px}.reconcile-message{padding:24px;border:1px solid var(--hub-line,#e1dfdd);background:var(--hub-card,#fff);font-size:13px}@media(max-width:800px){.reconcile-totals{grid-template-columns:repeat(2,minmax(0,1fr))}.reconcile-totals article{padding:14px}.reconcile-totals b{font-size:21px}.reconcile-filters{grid-template-columns:repeat(2,minmax(0,1fr))}.reconcile-head{align-items:start}.reconcile-head h1{font-size:23px}.reconcile-records>header{display:grid;grid-template-columns:minmax(0,1fr);justify-content:stretch}.reconcile-search{width:100%}.reconcile-tools{justify-content:space-between}.reconcile-tools .reconcile-search{width:auto;flex:1}.reconcile-note{align-items:start}}
</style>
