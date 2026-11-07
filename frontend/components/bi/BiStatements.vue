<script setup lang="ts">
import BiSkeleton from "./BiSkeleton.vue"
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { refDebounced } from '@vueuse/core'
import { Download, Paperclip, Plus, RefreshCw, Save, Trash2 } from 'lucide-vue-next'
import BiSelect from './BiSelect.vue'
import BiPager from './BiPager.vue'
import BiAssignPublisher from './BiAssignPublisher.vue'
import BiCaseDetail from './BiCaseDetail.vue'
import BiDialog from './BiDialog.vue'
import BiColumns from './BiColumns.vue'
import { useMyColumns } from '~/composables/useMyColumns'
import { api } from '~/lib/api/client'
import { toast } from '~/stores/toast'
import { errorMessage } from '~/lib/feedback'
import { type BiFile, day, fileUrl, full, monthLabel, uploadFinanceFile } from '~/lib/bi'
import { biMoney, biVAT, vMoney } from '~/lib/biMoney'

type Statement={id:string;advertiser_id:string;partner:string;period:string;status:'draft'|'sent'|'confirmed'|'locked';our_amount:number;partner_amount:number|null;diff_note:string;invoice_no:string;invoice_date?:string;invoice_amount:number|null;cases:number;paid:number;files:BiFile[]|null;vat_mode:string;vat_rate_bps:number;tax_base:number|null;vat_amount:number|null;invoice_total:number|null;statement_no?:string;invoice_kind?:'vat'|'tncn';received?:number;updated_at?:string;current_cases?:number;current_amount?:number;needs_refresh?:boolean}
type Item={member_amount?:number;disbursed_at?:string|null;move_note?:string;conversion_id:string;order:string;campaign_code:string;publisher_id:string|null;sale_name:string;approved_at:string;sale_amount:number;owed:number;paid:number;status?:string}
type Adjustment={id:string;amount:number;note:string;order:string;created_at:string}
type Move={id:string;order:string;from_period:string;to_period:string;note:string;by:string;created_at:string;undone_at:string|null;latest:boolean}
type HistEvent={at:string;kind:string;title:string;detail:string;by:string}
type CasePage={moves?:Move[];adjustments?:Adjustment[];items:Item[];total:number;all_cases:number;page:number;page_size:number;owed:number;paid:number;campaigns:Record<string,boolean>;can_assign:boolean}
const STATUS={draft:['Nháp','s-draft'],sent:['Đã gửi đối tác','s-sent'],confirmed:['Đối tác xác nhận','s-ok'],locked:['Đã chốt','s-lock']} as const
const statusOptions=Object.entries(STATUS).map(([value,[label]])=>({value,label}))
const client=useQueryClient(), owner=useBiOwner()
const partners=useQuery({queryKey:computed(()=>['/api/v1/advertisers',owner.value]),queryFn:()=>api<{data:{id:string;name:string}[]}>('/api/v1/advertisers')})
const statements=useQuery({queryKey:computed(()=>['/api/v1/tenant/finance/statements',owner.value]),queryFn:()=>api<{data:Statement[]}>('/api/v1/tenant/finance/statements')})
const list=computed(()=>statements.data.value?.data||[])
const listSearch=ref(''), listStatus=ref(''), listPage=ref(1), listSize=ref(25)
const filteredStatements=computed(()=>list.value.filter(s=>(!listStatus.value||s.status===listStatus.value)&&`${s.partner} ${s.period} ${s.invoice_no}`.toLocaleLowerCase('vi').includes(listSearch.value.toLocaleLowerCase('vi'))))
const shownStatements=computed(()=>filteredStatements.value.slice((listPage.value-1)*listSize.value,listPage.value*listSize.value))
watch([listSearch,listStatus,listSize],()=>listPage.value=1)
watch(filteredStatements,rows=>{listPage.value=Math.min(listPage.value,Math.max(1,Math.ceil(rows.length/listSize.value)))})
const months=Array.from({length:36},(_,i)=>{const d=new Date();d.setDate(1);d.setMonth(d.getMonth()-i);return `${d.getFullYear()}-${String(d.getMonth()+1).padStart(2,'0')}`})
const make=reactive({partner:'',period:months[1]!}), busy=ref(false), openId=ref(''), tab=ref('cases')
const cur=computed(()=>list.value.find(s=>s.id===openId.value))
const search=ref(''), debounced=refDebounced(search,250), campaign=ref(''), publisherFilter=ref(''), page=ref(1), size=ref(50), picked=ref<string[]>([])
const params=computed(()=>new URLSearchParams({page:String(page.value),page_size:String(size.value),q:debounced.value,campaign:campaign.value,publisher:publisherFilter.value}).toString())
const items=useQuery({queryKey:computed(()=>['/api/v1/tenant/finance/statements',owner.value,openId.value,'items',params.value]),queryFn:({signal})=>api<{data:CasePage}>(`/api/v1/tenant/finance/statements/${openId.value}/items?${params.value}`,{signal}),enabled:computed(()=>!!openId.value)})
const detail=computed(()=>items.data.value?.data)
// Lịch sử xử lý (owner, 2026-10-31: ai tạo, ai duyệt, khi nào): GET .../history reads the audit log + the month moves.
const histPage=ref(1), histSize=ref(25)
const history=useQuery({queryKey:computed(()=>['/api/v1/tenant/finance/statements',owner.value,openId.value,'history']),queryFn:({signal})=>api<{data:HistEvent[]}>(`/api/v1/tenant/finance/statements/${openId.value}/history`,{signal}),enabled:computed(()=>!!openId.value&&tab.value==='history')})
const histRows=computed(()=>history.data.value?.data||[])
const histShown=computed(()=>histRows.value.slice((histPage.value-1)*histSize.value,histPage.value*histSize.value))
const histSummary=computed(()=>{const rows=[...histRows.value].reverse();const pick=(k:string,label:string)=>{const e=rows.find(x=>x.kind===k||(k==='confirmed'&&x.title.endsWith('Đối tác xác nhận'))||(k==='locked'&&x.title.endsWith('Đã chốt')));return e?`${label} ${e.by||'—'} · ${new Date(e.at).toLocaleString('vi-VN')}`:''};return [pick('create','Tạo bởi'),pick('confirmed','Xác nhận bởi'),pick('locked','Chốt bởi')].filter(Boolean)})
watch([openId,histSize],()=>{histPage.value=1})
const movesPage=ref(1), movesSize=ref(25)
const movesShown=computed(()=>(detail.value?.moves||[]).slice((movesPage.value-1)*movesSize.value,movesPage.value*movesSize.value))
watch([openId,movesSize],()=>{movesPage.value=1})
watch([openId,debounced,campaign,publisherFilter,size],()=>{page.value=1;picked.value=[]})
watch(openId,()=>{search.value='';campaign.value='';publisherFilter.value='';tab.value='cases'})
watch(detail,v=>{if(v&&v.page!==page.value)page.value=v.page})
// Xác nhận & VAT (owner, 2026-10-31): VAT is worked out on the partner's confirmed figure only; the rate is 5 / 8 / 10 /
// 15 % or typed; the statement has its own number; total with VAT and what is really received after VAT are shown.
const VAT_RATES=['5','8','10','15']
// Hệ số hoa hồng / tỷ lệ nhận of a case: money ÷ giá trị đơn (owner, 2026-11-01: "hiện rõ ràng như hệ số hoa hồng,
// tỉ lệ nhận"); a fixed-fee case without an order value shows "—".
const pctOf=(n:number,sale:number)=>sale>0?`${(n*100/sale).toLocaleString('vi-VN',{maximumFractionDigits:2})}%`:'—'
// Hóa đơn (owner, 2026-11-01: "t có ký cá nhân và cty … thêm số hóa đơn để biết lưu mà sau này tìm … thuế vẫn tính
// như nhau"): Có xuất VAT (company, invoice number required) or Không VAT, trừ TNCN (personal). A label only.
const INVOICE_KINDS=[{value:'vat',label:'Có xuất VAT'},{value:'tncn',label:'Không VAT, trừ TNCN'}]
const edit=reactive({partner_amount:'',diff_note:'',invoice_no:'',statement_no:'',invoice_date:'',invoice_kind:'vat',vat_mode:'none',vat_pick:'8',vat_rate:'8'})
const draft=useBiDraft(()=>JSON.stringify(edit),busy)
const loadedId=ref(''), loadedVersion=ref<string>(), remoteChanged=ref(false)
function loadDocument(s:Statement){
  const r=String((s.vat_rate_bps||0)/100).replace('.',','), known=VAT_RATES.includes(r)
  Object.assign(edit,{partner_amount:s.partner_amount==null?'':full(s.partner_amount),diff_note:s.diff_note,invoice_no:s.invoice_no,invoice_kind:s.invoice_kind||'vat',statement_no:s.statement_no||'',invoice_date:s.invoice_date||'',vat_mode:s.vat_mode||'none',vat_pick:s.vat_mode==='none'?'8':known?r:'other',vat_rate:s.vat_mode==='none'?'8':r})
  loadedId.value=s.id;loadedVersion.value=s.updated_at;remoteChanged.value=false;draft.markClean()
}
watch(cur,s=>{if(!s)return;if(loadedId.value!==s.id||!draft.dirty.value)loadDocument(s);else if(s.updated_at!==loadedVersion.value)remoteChanged.value=true},{immediate:true})
watch(owner,()=>{draft.markClean();openId.value='';loadedId.value='';picked.value=[]})
watch(()=>edit.vat_pick,v=>{if(v!=='other')edit.vat_rate=v})
const rate=computed(()=>Math.round(Number(edit.vat_rate.replace(',','.'))*100))
const preview=computed(()=>{try{const amount=biMoney(edit.partner_amount);if(!Number.isFinite(rate.value)||rate.value<0||rate.value>10000)throw new Error('Nhập thuế suất VAT từ 0 đến 100%.');if(amount==null)return {base:0,vat:0,total:0,error:'',waiting:true};return {...biVAT(amount,edit.vat_mode,rate.value),error:'',waiting:false}}catch(e){return {base:0,vat:0,total:0,error:(e as Error).message,waiting:false}}})
const money=(n:number)=>preview.value.error||preview.value.waiting?'—':full(n)
// Chênh lệch = the partner's confirmed figure − our claim, whatever the VAT mode (owner, 2026-10-31).
const confirmed=computed(()=>{try{return biMoney(edit.partner_amount)}catch{return null}})
// Owner, 2026-11-01: "Số tiền hệ thống ghi nhận, Số tiền Đối soát chốt" — the system figure is only a reference.
const signed=(n:number)=>(n>0?'+':'')+full(n)
const vatLabel=computed(()=>edit.vat_mode==='none'?'Không tính VAT':`${edit.vat_rate}% · ${edit.vat_mode==='inclusive'?'đã gồm trong số chốt':'cộng thêm vào số chốt'}`)
const diff=computed(()=>confirmed.value==null?0:confirmed.value-(cur.value?.our_amount||0))
// Any case can be (re)assigned (owner, 2026-11-01: "gán sai cho pub là khỏi có cơ hội gán lại luôn à?"); a case already
// on someone needs a reason, and one whose commission was paid out is refused by the server.
const eligible=computed(()=>detail.value?.items.map(i=>i.conversion_id)||[])
// A case row opens its detail: Lịch sử gán Publisher and Lịch sử xử lý.
const caseOpen=ref<Item|null>(null)
const pickedCases=computed(()=>(detail.value?.items||[]).filter(i=>picked.value.includes(i.conversion_id)).map(i=>({id:i.conversion_id,order:i.order,current:i.publisher_id?i.sale_name:''})))
function pickAll(){picked.value=eligible.value.every(id=>picked.value.includes(id))?picked.value.filter(id=>!eligible.value.includes(id)):[...new Set([...picked.value,...eligible.value])]}
async function refresh(){await Promise.all(['/api/v1/tenant/finance/statements','/api/v1/tenant/finance/taxes'].map(k=>client.invalidateQueries({queryKey:[k]},{throwOnError:true})))}
async function openDocument(id:string){if(await draft.confirmDiscard())openId.value=id}
async function closeDocument(){if(await draft.confirmDiscard()){draft.markClean();openId.value=''}}
async function reloadDocument(){if(await draft.confirmDiscard()){if(cur.value)loadDocument(cur.value);await refresh();if(cur.value)loadDocument(cur.value)}}
// Tạo biên bản in its own dialog (owner, 2026-11-01: "bấm tạo mới ra chọn kỳ này kia chứ, hộp thoại popup rõ ràng").
const creating=ref(false)
const existing=computed(()=>list.value.find(s=>s.advertiser_id===make.partner&&s.period===make.period))
function startCreate(){make.partner='';creating.value=true}
async function create(){
  if(!make.partner)return;busy.value=true
  try{const r=await api<{data:{id:string;cases:number}}>('/api/v1/tenant/finance/statements',{method:'POST',body:{advertiser_id:make.partner,period:make.period}});await refresh();creating.value=false;openId.value=r.data.id;toast({tone:'success',title:`Đã tạo biên bản ${r.data.cases} case`})}
  catch(e){toast({tone:'error',title:(e as Error).message})}finally{busy.value=false}
}
async function save(status?:Statement['status']){
  const s=cur.value;if(!s||busy.value)return
  let partnerAmount:number|null
  try{partnerAmount=biMoney(edit.partner_amount);if(preview.value.error)throw new Error(preview.value.error);if(preview.value.total>9_000_000_000_000_000)throw new Error('Tổng gồm VAT vượt giới hạn hỗ trợ.');if((status==='confirmed'||status==='locked')&&partnerAmount==null)throw new Error('Nhập số tiền đối soát chốt trước khi xác nhận hoặc chốt biên bản.');if((status==='confirmed'||status==='locked')&&edit.invoice_kind==='vat'&&!edit.invoice_no.trim())throw new Error('Hóa đơn có xuất VAT: nhập số hóa đơn.')}
  catch(e){tab.value='invoice';toast({tone:'error',title:(e as Error).message});return}
  if(status==='locked'&&!await askConfirm({kind:'lock',title:`Chốt biên bản ${s.partner} kỳ ${s.period}?`,body:'Số liệu và VAT sẽ được khóa. Kiểm tra số xác nhận và hóa đơn trước khi chốt.',ok:'Chốt biên bản'}))return
  busy.value=true
  try{await api(`/api/v1/tenant/finance/statements/${s.id}`,{method:'PUT',body:{...(status?{status}:{}),partner_amount:partnerAmount,diff_note:edit.diff_note,invoice_no:edit.invoice_kind==='vat'?edit.invoice_no:'',invoice_kind:edit.invoice_kind,statement_no:edit.statement_no,invoice_date:edit.invoice_date,invoice_amount:null,vat_mode:edit.vat_mode,vat_rate_bps:edit.vat_mode==='none'?0:rate.value,expected_updated_at:loadedVersion.value}});await refresh();if(cur.value)loadDocument(cur.value);toast({tone:'success',title:status?`Biên bản: ${STATUS[status][0]}`:'Đã lưu biên bản và VAT'})}
  catch(e){if((e as {status?:number}).status===409)remoteChanged.value=true;else tab.value='invoice';toast({tone:'error',title:(e as Error).message})}finally{busy.value=false}
}
// Owner, 2026-10-31: a confirmed / locked statement records its money with just the bank reference, and a locked
// one opens again with a reason (backend finance_statement_actions.go).
// Only money really recorded counts as received — a case's own "đã giải ngân" status is not money from the partner.
const openLeft=computed(()=>cur.value&&cur.value.tax_base!=null?Math.max(0,cur.value.tax_base-(cur.value.received||0)):0)
// What "Ghi nhận tiền về" records, worked out like the server (finance_statement_actions.go): the partner's confirmed
// figure minus what came in, plus its share of VAT.
// What "Ghi nhận tiền về" records, like the server (finance_statement_actions.go): the statement's "Thực nhận sau
// VAT" minus what was already recorded — no VAT on top (owner, 2026-10-31).
const receiveNow=computed(()=>({net:openLeft.value,vat:0,total:openLeft.value}))
// Ghi nhận tiền về asks the bank code and the day the money came (owner, 2026-11-01: "chưa cho chọn ngày tiền về"),
// today by default, never a future day (the server checks the same).
const todayVN=()=>new Date(Date.now()+7*3600e3).toISOString().slice(0,10)
const rcv=reactive({open:false,ref:'',day:''})
function receive(){if(!cur.value)return;Object.assign(rcv,{open:true,ref:'',day:todayVN()})}
async function confirmReceive(){
  const s=cur.value;if(!s||!rcv.ref.trim()||!rcv.day)return
  busy.value=true
  try{const r=await api<{data:{amount:number}}>(`/api/v1/tenant/finance/statements/${s.id}/receive`,{method:'POST',body:{bank_ref:rcv.ref.trim(),received_on:rcv.day}});rcv.open=false;await refresh();await Promise.all(['/api/v1/tenant/finance/receipts','/api/v1/tenant/reconcile'].map(k=>client.invalidateQueries({queryKey:[k]})));toast({tone:'success',title:`Đã ghi nhận tiền về ${full(r.data.amount)} đ ngày ${day(rcv.day)}`})}
  catch(e){toast({tone:'error',title:errorMessage(e,'Không ghi nhận được tiền về')})}
  finally{busy.value=false}
}
async function unlock(){
  const s=cur.value;if(!s)return
  const reason=await askText({kind:'unlock',title:`Mở chốt biên bản ${s.partner} kỳ ${monthLabel(s.period)}?`,body:'Biên bản về trạng thái Đối tác xác nhận để sửa, rồi chốt lại. Tiền đã ghi nhận giữ nguyên.',input:{label:'Lý do mở chốt',required:true,multiline:true},ok:'Mở chốt'})
  if(reason==null)return
  busy.value=true
  try{await api(`/api/v1/tenant/finance/statements/${s.id}/unlock`,{method:'POST',body:{reason:reason.trim()}});await refresh();if(cur.value)loadDocument(cur.value);toast({tone:'success',title:'Đã mở chốt biên bản'})}
  catch(e){toast({tone:'error',title:errorMessage(e,'Không mở chốt được')})}
  finally{busy.value=false}
}
// Ngoại lệ (owner, 2026-10-31): move one case to another month, + / − adjustments (backend finance_exceptions.go).
const move=reactive({order:'',period:'',note:''}), adjust=reactive({amount:'',order:'',note:''}), moving=ref(false), adjusting=ref(false)
watch(openId,()=>{Object.assign(move,{order:'',period:cur.value?.period||'',note:''});Object.assign(adjust,{amount:'',order:'',note:''})})
// Chuyển kỳ / điều chỉnh in dialogs (owner, 2026-11-01: "rà soát lại hết mấy cái vô dụng như này").
function startMove(i?:Item){if(i){const [y,m]=(cur.value?.period||'').split('-').map(Number);const d=new Date(y!,m!,1);Object.assign(move,{order:i.order,period:`${d.getFullYear()}-${String(d.getMonth()+1).padStart(2,'0')}`,note:''})}else Object.assign(move,{order:'',period:cur.value?.period||'',note:''});moving.value=true}
async function afterException(msg:string){await refresh();await client.invalidateQueries({queryKey:['/api/v1/tenant/finance/statements']});toast({tone:'success',title:msg})}
async function doMove(){const s=cur.value;if(!s)return;busy.value=true
  try{const r=await api<{data:{order:string;period:string}}>(`/api/v1/tenant/finance/statements/${s.id}/move`,{method:'POST',body:{order:move.order.trim(),period:move.period||s.period,note:move.note.trim()}});Object.assign(move,{order:'',note:''});moving.value=false;await afterException(`Đã chuyển case ${r.data.order} sang kỳ ${monthLabel(r.data.period)}`)}
  catch(e){toast({tone:'error',title:errorMessage(e,'Không chuyển kỳ được')})}finally{busy.value=false}}
async function undoMove(m:Move){const s=cur.value;if(!s)return
  if(!await askConfirm({kind:'undo',title:`Hoàn tác chuyển kỳ case ${m.order}?`,body:`Case quay về kỳ ${monthLabel(m.from_period)}. Biên bản các kỳ liên quan được tính lại.`,ok:'Hoàn tác'}))return
  busy.value=true
  try{await api(`/api/v1/tenant/finance/statements/${s.id}/moves/${m.id}/undo`,{method:'POST'});await afterException(`Đã đưa case ${m.order} về kỳ ${monthLabel(m.from_period)}`)}
  catch(e){toast({tone:'error',title:errorMessage(e,'Không hoàn tác được')})}finally{busy.value=false}}
async function doAdjust(){const s=cur.value;if(!s)return
  const raw=adjust.amount.trim(),neg=raw.startsWith('-'),n=Number(raw.replace(/[^\d]/g,''))*(neg?-1:1)
  if(!n)return void toast({tone:'error',title:'Nhập số tiền điều chỉnh khác 0'})
  busy.value=true
  try{await api(`/api/v1/tenant/finance/statements/${s.id}/adjustments`,{method:'POST',body:{amount:n,order:adjust.order.trim(),note:adjust.note.trim()}});Object.assign(adjust,{amount:'',order:'',note:''});adjusting.value=false;await afterException('Đã thêm dòng điều chỉnh')}
  catch(e){toast({tone:'error',title:errorMessage(e,'Không thêm được điều chỉnh')})}finally{busy.value=false}}
async function dropAdjust(a:Adjustment){const s=cur.value;if(!s)return
  if(!await askConfirm({kind:'delete',title:`Bỏ dòng điều chỉnh ${full(a.amount)} đ?`,body:a.note,ok:'Bỏ'}))return
  busy.value=true
  try{await api(`/api/v1/tenant/finance/statements/${s.id}/adjustments/${a.id}`,{method:'DELETE'});await afterException('Đã bỏ dòng điều chỉnh')}
  catch(e){toast({tone:'error',title:errorMessage(e,'Không bỏ được')})}finally{busy.value=false}}
async function refreshCases(){
  if(!cur.value||!await draft.confirmDiscard())return
  if(!await askConfirm({kind:'undo',title:'Cập nhật case của biên bản nháp?',body:'Lấy lại các case hợp lệ trong kỳ và tính lại số hệ thống ghi nhận. Số đối soát chốt và bản đã chốt giữ nguyên.',ok:'Cập nhật case'}))return
  const id=cur.value.id;loadDocument(cur.value);busy.value=true
  try{const r=await api<{data:{cases:number}}>(`/api/v1/tenant/finance/statements/${id}/refresh`,{method:'POST'});await refresh();if(cur.value)loadDocument(cur.value);toast({tone:'success',title:`Đã cập nhật ${r.data.cases} case`})}catch(e){toast({tone:'error',title:(e as Error).message})}finally{busy.value=false}
}
async function remove(s:Statement){if(!await askConfirm({kind:'delete',title:`Xóa biên bản nháp ${s.partner} kỳ ${s.period}?`,ok:'Xóa'}))return;try{await api(`/api/v1/tenant/finance/statements/${s.id}`,{method:'DELETE'});await refresh()}catch(e){toast({tone:'error',title:(e as Error).message})}}
async function attach(e:Event){const input=e.target as HTMLInputElement,f=input.files?.[0];if(!f||!cur.value)return;try{await uploadFinanceFile('statement',cur.value.id,f);await refresh()}catch(e){toast({tone:'error',title:(e as Error).message})}finally{input.value=''}}
async function exportItems(){
  if(!cur.value||draft.dirty.value||remoteChanged.value)return
  try{const query=new URLSearchParams({q:debounced.value,campaign:campaign.value,publisher:publisherFilter.value});const res=await fetch(`/api/v1/tenant/finance/statements/${cur.value.id}/export?${query}`,{credentials:'include'});if(!res.ok)throw new Error((await res.json().catch(()=>({}))).error?.message||'Không xuất được biên bản');const a=document.createElement('a');a.href=URL.createObjectURL(await res.blob());a.download=`bien-ban-${cur.value.period}.xlsx`;a.click();setTimeout(()=>URL.revokeObjectURL(a.href),2000)}catch(e){toast({tone:'error',title:(e as Error).message})}
}
// Columns each person picks for themselves (owner, 2026-11-07: "làm tất cả các modules"). Excel export stays full.
const listCols=useMyColumns('ds.statements',[{key:'period',label:'Kỳ'},{key:'partner',label:'Đối tác',required:true},{key:'cases',label:'Case',cls:'n'},{key:'our_amount',label:'Hệ thống ghi nhận',cls:'n'},{key:'partner_amount',label:'Đối soát chốt',cls:'n'},{key:'diff',label:'Chênh lệch',cls:'n'},{key:'tax_base',label:'Thực nhận sau VAT',cls:'n'},{key:'received',label:'Đã nhận',cls:'n'},{key:'left',label:'Còn phải nhận',cls:'n'},{key:'status',label:'Trạng thái'}])
const caseCols=useMyColumns('ds.statements.cases',[{key:'order',label:'Mã đơn',required:true},{key:'campaign',label:'Chiến dịch'},{key:'publisher',label:'Publisher'},{key:'approved_at',label:'Ngày đối soát'},{key:'disbursed_at',label:'Ngày giải ngân'},{key:'sale_amount',label:'Giá trị đơn',cls:'n'},{key:'rate',label:'Hệ số HH',cls:'n'},{key:'owed',label:'Hệ thống ghi nhận',cls:'n'},{key:'member_amount',label:'Chi thành viên',cls:'n'},{key:'member_rate',label:'Tỷ lệ nhận',cls:'n'},{key:'kept',label:'Công ty giữ',cls:'n'},{key:'paid',label:'Đã nhận',cls:'n'},{key:'left',label:'Còn lại',cls:'n'}])
const caseTitles:Record<string,string>={rate:'Hoa hồng đối tác trả / giá trị đơn',member_rate:'Hoa hồng thành viên nhận / giá trị đơn (mọi người, mọi kỳ)'}
const moveCols=useMyColumns('ds.statements.moves',[{key:'created_at',label:'Thời gian'},{key:'order',label:'Mã đơn',required:true},{key:'from_period',label:'Từ kỳ'},{key:'to_period',label:'Sang kỳ'},{key:'note',label:'Lý do'},{key:'by',label:'Người chuyển'}])
const adjCols=useMyColumns('ds.statements.adjustments',[{key:'created_at',label:'Ngày'},{key:'order',label:'Mã đơn'},{key:'note',label:'Lý do',required:true},{key:'amount',label:'Số tiền',cls:'n',required:true}])
// "Tổng điều chỉnh" sits in the first shown column that is not the amount (Lý do is required, so there is one).
const adjLabelKey=computed(()=>adjCols.shown.find(c=>c.key!=='amount')?.key)
</script>
<template>
 <div class="bi-page bi-statements">
  <section class="v bi-statement-list">
   <header class="v-h"><div><h4>Biên bản đối soát</h4><p class="bi-muted">Chọn một biên bản để so số hệ thống ghi nhận với số đối soát chốt, hóa đơn và tiền về.</p></div><BiColumns :cols="listCols"/><button type="button" class="pay-btn" @click="startCreate"><Plus :size="14"/> Tạo biên bản</button></header>
   <BiDialog v-if="creating" title="Tạo biên bản đối soát" sub="Chọn đối tác và kỳ. Biên bản lấy mọi case đã duyệt của đối tác trong kỳ (kể cả case chuyển kỳ), để so số hệ thống ghi nhận với số hai bên chốt." :busy="busy" @close="creating=false">
    <div class="frm bi-create-frm"><label>Đối tác *<BiSelect v-model="make.partner" label="Đối tác" placeholder="Chọn đối tác" :options="(partners.data.value?.data||[]).map(p=>({value:p.id,label:p.name}))"/></label><label>Kỳ đối soát *<BiSelect v-model="make.period" label="Kỳ đối soát" :options="months.map(m=>({value:m,label:monthLabel(m)}))"/></label></div>
    <p v-if="existing" class="bi-notice is-warning">Đã có biên bản {{existing.partner}} kỳ {{monthLabel(existing.period)}} ({{STATUS[existing.status][0]}}, {{existing.cases}} case). <button type="button" class="link-btn" @click="creating=false;openDocument(existing.id)">Mở biên bản này</button></p>
    <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="creating=false">Hủy</button><button type="button" class="pay-btn" :disabled="busy||!make.partner||!!existing" @click="create">Tạo biên bản</button></template>
   </BiDialog>
   <div class="bi-document-filters"><input v-model="listSearch" type="search" aria-label="Tìm biên bản" placeholder="Tìm đối tác, kỳ, số hóa đơn"/><BiSelect v-model="listStatus" label="Trạng thái biên bản" placeholder="Mọi trạng thái" clearable :options="statusOptions"/><span class="bi-muted">{{filteredStatements.length}} biên bản</span></div>
   <BiSkeleton v-if="statements.isPending.value" /><p v-else-if="statements.isError.value" role="alert" class="bi-notice is-error">{{(statements.error.value as Error).message}}</p>
   <template v-else><div class="v-scroll"><table class="v-table v-table--sticky">
<thead><tr><th v-for="c in listCols.shown" :key="c.key" :class="c.cls">{{c.label}}</th><th/></tr></thead>
<tbody>
<tr v-for="s in shownStatements" :key="s.id" class="row-click" tabindex="0" @click="openDocument(s.id)" @keydown.enter="openDocument(s.id)"><template v-for="c in listCols.shown" :key="c.key">
<td v-if="c.key==='period'">{{monthLabel(s.period)}}</td>
<td v-else-if="c.key==='partner'"><b>{{s.partner}}</b><small class="bi-muted bi-docno">{{[s.statement_no,s.invoice_kind==='tncn'?'Cá nhân · Không VAT, trừ TNCN':(s.invoice_no?'HĐ '+s.invoice_no:'Có xuất VAT · chưa có số HĐ')].filter(Boolean).join(' · ')}}</small><small v-if="s.status==='draft'&&s.needs_refresh" class="bi-changed">Có thay đổi nguồn</small></td>
<td v-else-if="c.key==='cases'" class="n">{{s.cases}}</td>
<td v-else-if="c.key==='our_amount'" class="n">{{full(s.our_amount)}}</td>
<td v-else-if="c.key==='partner_amount'&&s.partner_amount==null" class="n bi-muted bi-wait">Chưa chốt</td>
<td v-else-if="['diff','tax_base','received','left'].includes(c.key)&&s.partner_amount==null" class="n bi-muted">—</td>
<td v-else-if="c.key==='partner_amount'" class="n"><b>{{full(s.partner_amount??0)}}</b></td>
<td v-else-if="c.key==='diff'" class="n" :class="{warn:s.partner_amount!==s.our_amount}">{{signed((s.partner_amount??0)-s.our_amount)}}</td>
<td v-else-if="c.key==='tax_base'" class="n">{{full(s.tax_base??0)}}</td>
<td v-else-if="c.key==='received'" class="n">{{full(s.received||0)}}</td>
<td v-else-if="c.key==='left'" class="n" :class="{warn:(s.tax_base??0)>(s.received||0)}">{{full(Math.max(0,(s.tax_base??0)-(s.received||0)))}}</td>
<td v-else-if="c.key==='status'"><span class="st" :class="STATUS[s.status][1]">{{STATUS[s.status][0]}}</span></td>
</template><td><button v-if="s.status==='draft'" class="del" type="button" :aria-label="`Xóa biên bản ${s.partner}`" @click.stop="remove(s)"><Trash2 :size="14"/></button></td></tr>
<tr v-if="!shownStatements.length"><td :colspan="listCols.colspan(1)" class="v-empty">Không có biên bản khớp bộ lọc.</td></tr>
</tbody></table></div><BiPager v-model:page="listPage" v-model:size="listSize" :total="filteredStatements.length" label="biên bản"/></template>
  </section>
  <!-- Chi tiết biên bản: popup rộng (owner, 2026-11-03: bấm xem thì hiện popup cho gọn, danh sách vẫn ở nền) -->
  <BiDialog v-if="openId&&cur" wide :title="`${cur.partner} / ${monthLabel(cur.period)}`" @close="closeDocument">
  <div class="bi-statement-document">
   <div class="frm-inline" style="margin-bottom:8px"><span class="st" :class="STATUS[cur.status][1]">{{STATUS[cur.status][0]}}</span><span v-if="draft.dirty.value" class="bi-dirty">Chưa lưu thay đổi</span><button v-if="cur.status==='draft'" type="button" class="ghost-btn" :disabled="busy" @click="refreshCases"><RefreshCw :size="14"/>Cập nhật case trong kỳ</button><button type="button" class="link-btn" :disabled="items.isFetching.value||draft.dirty.value||remoteChanged" :title="draft.dirty.value?'Lưu thay đổi trước khi xuất':''" @click="exportItems"><Download :size="14"/>Xuất tất cả case đã lọc</button></div>
   <p v-if="remoteChanged" class="bi-notice is-warning" role="alert">Biên bản đã thay đổi ở phiên khác. Nội dung bạn đang nhập vẫn được giữ.<button type="button" class="link-btn" @click="reloadDocument">Nạp bản mới</button></p>
   <p v-if="cur.status==='draft'&&cur.needs_refresh" class="bi-notice is-warning">Biên bản đang giữ {{cur.cases}} case; dữ liệu nguồn hiện có {{cur.current_cases}} case với {{full(cur.current_amount||0)}} đ trước VAT. Bấm “Cập nhật case trong kỳ” để cập nhật bản nháp.</p>
   <div class="bi-document-totals"><article><span>Case trong biên bản</span><b>{{cur.cases}}</b></article><article><span>Hệ thống ghi nhận</span><b>{{full(cur.our_amount)}} đ</b><small>Tổng các case, trước VAT</small></article><article><span>Đối soát chốt</span><b>{{confirmed==null?'Chưa chốt':full(confirmed)+' đ'}}</b><small v-if="confirmed!=null" :class="{warn:diff!==0}">Chênh lệch {{signed(diff)}} đ</small></article><article><span>VAT{{draft.dirty.value?' (đang soạn)':''}}</span><b>{{money(preview.vat)}}{{preview.waiting||preview.error?'':' đ'}}</b><small>{{vatLabel}}</small></article><article><span>Thực nhận sau VAT</span><b>{{money(preview.base)}}{{preview.waiting||preview.error?'':' đ'}}</b><small v-if="!preview.waiting&&!preview.error">Tổng gồm VAT {{full(preview.total)}} đ</small></article><article><span>Đã nhận</span><b>{{full(cur.received||0)}} đ</b><small v-if="cur.tax_base!=null" :class="{warn:openLeft>0}">Còn phải nhận {{full(openLeft)}} đ</small></article></div>
   <nav class="bi-document-tabs" aria-label="Nội dung biên bản"><button type="button" :class="{'is-on':tab==='cases'}" @click="tab='cases'">Danh sách case <small>{{cur.cases}}</small></button><button type="button" :class="{'is-on':tab==='invoice'}" @click="tab='invoice'">Xác nhận & VAT</button><button type="button" :class="{'is-on':tab==='adjust'}" @click="tab='adjust'">Ngoại lệ & điều chỉnh <small>{{detail?.adjustments?.length||0}}</small></button><button type="button" :class="{'is-on':tab==='history'}" @click="tab='history'">Lịch sử xử lý</button><button type="button" :class="{'is-on':tab==='moves'}" @click="tab='moves'">Lịch sử chuyển kỳ <small>{{detail?.moves?.length||0}}</small></button><button type="button" :class="{'is-on':tab==='files'}" @click="tab='files'">Chứng từ <small>{{cur.files?.length||0}}</small></button></nav>
   <template v-if="tab==='cases'">
    <div class="bi-document-filters"><input v-model="search" type="search" aria-label="Tìm case biên bản" placeholder="Tìm mã đơn hoặc tên Publisher"/><BiSelect v-model="campaign" label="Chiến dịch trong biên bản" placeholder="Mọi chiến dịch" clearable :options="Object.keys(detail?.campaigns||{}).map(code=>({value:code,label:code}))"/><BiSelect v-model="publisherFilter" label="Tình trạng gán Publisher" placeholder="Tất cả Publisher" clearable :options="[{value:'assigned',label:'Đã gán Publisher'},{value:'unassigned',label:'Chưa gán Publisher'}]"/><span class="bi-muted">{{detail?.total||0}} kết quả</span><BiColumns :cols="caseCols"/></div>
    <BiAssignPublisher v-if="detail?.can_assign" :ids="picked" :cases="pickedCases" @assigned="picked=[]"/>
    <BiSkeleton v-if="items.isPending.value" /><p v-else-if="items.isError.value" role="alert" class="bi-notice is-error">{{(items.error.value as Error).message}}</p>
    <template v-else-if="detail"><div class="v-scroll bi-statement-cases"><table class="v-table v-table--sticky">
<thead><tr><th v-if="detail.can_assign"><input type="checkbox" aria-label="Chọn mọi case trong trang" :checked="!!eligible.length&&eligible.every(id=>picked.includes(id))" @change="pickAll"/></th><th v-for="c in caseCols.shown" :key="c.key" :class="c.cls" :title="caseTitles[c.key]">{{c.label}}</th><th/></tr></thead>
<tbody>
<tr v-for="i in detail.items" :key="i.conversion_id" class="row-click" :class="{'is-picked':caseOpen?.conversion_id===i.conversion_id}" @click="caseOpen=i"><td v-if="detail.can_assign" @click.stop><input v-model="picked" type="checkbox" :value="i.conversion_id" :aria-label="`Chọn case ${i.order}`"/></td><template v-for="c in caseCols.shown" :key="c.key">
<td v-if="c.key==='order'">{{i.order}}<span v-if="i.move_note" class="bi-moved" :title="i.move_note">Ngoại lệ</span></td>
<td v-else-if="c.key==='campaign'">{{i.campaign_code}}</td>
<td v-else-if="c.key==='publisher'"><span :class="{'bi-unassigned':!i.publisher_id}">{{i.sale_name||'Chưa gán Publisher'}}</span></td>
<td v-else-if="c.key==='approved_at'">{{day(i.approved_at)}}</td>
<td v-else-if="c.key==='disbursed_at'">{{i.disbursed_at?day(i.disbursed_at):'—'}}</td>
<td v-else-if="c.key==='sale_amount'" class="n">{{full(i.sale_amount)}}</td>
<td v-else-if="c.key==='rate'" class="n">{{pctOf(i.owed,i.sale_amount)}}</td>
<td v-else-if="c.key==='owed'" class="n">{{full(i.owed)}}</td>
<td v-else-if="c.key==='member_amount'" class="n">{{full(i.member_amount||0)}}</td>
<td v-else-if="c.key==='member_rate'" class="n">{{pctOf(i.member_amount||0,i.sale_amount)}}</td>
<td v-else-if="c.key==='kept'" class="n" :class="{warn:i.owed-(i.member_amount||0)<0}">{{full(i.owed-(i.member_amount||0))}}</td>
<td v-else-if="c.key==='paid'" class="n">{{full(i.paid)}}</td>
<td v-else-if="c.key==='left'" class="n">{{full(Math.max(i.owed-i.paid,0))}}</td>
</template><td><button v-if="cur.status==='draft'" type="button" class="link-btn" @click.stop="startMove(i)">Chuyển kỳ</button></td></tr>
<tr v-if="!detail.items.length"><td :colspan="caseCols.colspan(detail.can_assign?2:1)" class="v-empty">Không có case khớp bộ lọc.</td></tr>
</tbody></table></div><BiPager v-model:page="page" v-model:size="size" :total="detail.total" label="case"/><p class="bi-muted bi-document-case-total">Tổng {{detail.total}} case đã lọc: hệ thống ghi nhận <b>{{full(detail.owed)}} đ</b> · đã nhận <b>{{full(detail.paid)}} đ</b> · còn lại <b>{{full(Math.max(detail.owed-detail.paid,0))}} đ</b>.</p></template>
   </template>
   <template v-else-if="tab==='invoice'"><p v-if="preview.error" class="bi-notice is-error" role="alert">{{preview.error}}</p><fieldset :disabled="busy||cur.status==='locked'" class="frm bi-invoice-form"><label>Hệ thống ghi nhận (trước VAT)<input :value="full(cur.our_amount)" disabled/></label><label>Số tiền đối soát chốt *<input v-model="edit.partner_amount" v-money inputmode="numeric" placeholder="Số tiền hai bên chốt trong biên bản"/></label><label>Chênh lệch (chốt − hệ thống)<input :value="preview.waiting||preview.error?'—':full(diff)" disabled :class="{warn:diff!==0}"/></label><label>Hóa đơn *<BiSelect v-model="edit.invoice_kind" label="Hóa đơn" :disabled="cur.status==='locked'" :options="INVOICE_KINDS"/></label><label v-if="edit.invoice_kind==='vat'">Số hóa đơn *<input v-model="edit.invoice_no" maxlength="60" placeholder="Bắt buộc khi có xuất VAT"/></label><label v-if="edit.invoice_kind==='vat'">Ngày hóa đơn<input v-model="edit.invoice_date" type="date"/></label><label>Cách tính VAT<BiSelect v-model="edit.vat_mode" label="Cách tính VAT" :disabled="cur.status==='locked'" :options="[{value:'none',label:'Không tính VAT'},{value:'exclusive',label:'Số tiền chưa bao gồm VAT (+ VAT = tổng số tiền)'},{value:'inclusive',label:'Số tiền đã bao gồm VAT (tách thuế VAT ra)'}]"/></label><label>Thuế suất VAT<BiSelect v-model="edit.vat_pick" label="Thuế suất VAT" :disabled="cur.status==='locked'||edit.vat_mode==='none'" :options="[...VAT_RATES.map(r=>({value:r,label:r+'%'})),{value:'other',label:'Tự nhập'}]"/></label><label>Thuế suất tự nhập (%)<input v-model="edit.vat_rate" inputmode="decimal" :disabled="edit.vat_mode==='none'||edit.vat_pick!=='other'"/></label><label>Tiền trước VAT<input :value="money(preview.base)" disabled/></label><label>Tiền thuế GTGT<input :value="money(preview.vat)" disabled/></label><label>Tổng tiền thanh toán (gồm VAT)<input :value="money(preview.total)" disabled/></label><label>Thực nhận sau VAT<input :value="money(preview.base)" disabled/></label><label>Số biên bản đối soát<input v-model="edit.statement_no" maxlength="60" placeholder="VD: BB-AT-08/2026"/></label><label class="wide">Giải trình chênh lệch<input v-model="edit.diff_note" maxlength="1000" placeholder="Bắt buộc nếu số đối soát chốt khác số hệ thống ghi nhận"/></label></fieldset><p class="bi-muted">Hóa đơn chỉ để biết khoản này ký công ty (Có xuất VAT, bắt buộc số hóa đơn) hay cá nhân (Không VAT, trừ TNCN); cách tính thuế như nhau. VAT, tổng tiền và thực nhận tính trên số đối soát chốt (hệ thống không đúng 100%). Xóa số chốt để trả về chưa chốt. Thay đổi chỉ được lưu khi bấm Lưu thay đổi.</p></template>
   <template v-else-if="tab==='history'">
    <p v-if="histSummary.length" class="bi-muted bi-hist-sum">{{histSummary.join('  ·  ')}}</p>
    <ol class="bi-timeline"><li v-for="(e,n) in histShown" :key="n+e.at+e.kind"><time>{{new Date(e.at).toLocaleString('vi-VN')}}</time><div><b>{{e.title}}</b><span class="bi-muted"> · {{e.by||'Hệ thống'}}</span><p v-if="e.detail" class="bi-muted">{{e.detail}}</p></div></li><li v-if="!histRows.length" class="v-empty">Chưa có thao tác nào được ghi lại.</li></ol>
    <BiPager v-model:page="histPage" v-model:size="histSize" :total="histRows.length" label="thao tác"/>
   </template>
   <template v-else-if="tab==='moves'">
    <p class="bi-muted">Các lần chuyển case vào / ra khỏi kỳ {{monthLabel(cur.period)}}. Muốn chuyển kỳ, vào tab Ngoại lệ & điều chỉnh hoặc bấm Chuyển kỳ ở dòng case.</p>
     <div class="bi-cols-bar"><BiColumns :cols="moveCols"/></div>
     <table class="v-table">
<thead><tr><th v-for="c in moveCols.shown" :key="c.key" :class="c.cls">{{c.label}}</th><th/></tr></thead>
<tbody>
<tr v-for="m in movesShown" :key="m.id" :class="{'bi-undone':m.undone_at}"><template v-for="c in moveCols.shown" :key="c.key">
<td v-if="c.key==='created_at'">{{new Date(m.created_at).toLocaleString('vi-VN')}}</td>
<td v-else-if="c.key==='order'">{{m.order}}</td>
<td v-else-if="c.key==='from_period'">{{monthLabel(m.from_period)}}</td>
<td v-else-if="c.key==='to_period'">{{monthLabel(m.to_period)}}</td>
<td v-else-if="c.key==='note'">{{m.note}}</td>
<td v-else-if="c.key==='by'">{{m.by||'—'}}</td>
</template><td><span v-if="m.undone_at" class="bi-muted">Đã hoàn tác {{new Date(m.undone_at).toLocaleDateString('vi-VN')}}</span><button v-else-if="m.latest" type="button" class="link-btn" :disabled="busy" @click="undoMove(m)">Hoàn tác</button></td></tr>
<tr v-if="!(detail?.moves||[]).length"><td :colspan="moveCols.colspan(1)" class="v-empty">Chưa chuyển kỳ case nào vào / ra khỏi kỳ này.</td></tr>
</tbody></table>
    <BiPager v-model:page="movesPage" v-model:size="movesSize" :total="(detail?.moves||[]).length" label="lần chuyển"/>
   </template>
   <template v-else-if="tab==='adjust'">
    <p class="bi-muted">Ngoại lệ khi đối soát: case tạo tháng này nhưng đối tác ghi nhận tháng khác thì <b>chuyển kỳ</b> cho case; tiền sai do giải ngân sai hoặc đối tác điều chỉnh thì thêm <b>dòng điều chỉnh</b> (+ / −). Biên bản phải ở Nháp để chuyển kỳ, chưa xác nhận để điều chỉnh.</p>
    <div class="bi-exc-acts"><button type="button" class="pay-btn" :disabled="cur.status!=='draft'" :title="cur.status!=='draft'?'Biên bản phải ở Nháp để chuyển kỳ':''" @click="startMove()"><Plus :size="14"/> Chuyển kỳ case</button><button type="button" class="ghost-btn" :disabled="cur.status==='confirmed'||cur.status==='locked'" :title="cur.status==='confirmed'||cur.status==='locked'?'Biên bản đã xác nhận: mở chốt để điều chỉnh':''" @click="adjusting=true"><Plus :size="14"/> Thêm điều chỉnh tiền</button></div>
    <BiDialog v-if="moving" title="Chuyển kỳ đối soát cho một case" :sub="`Case tạo tháng này nhưng đối tác ghi nhận tháng khác. Chọn kỳ ${monthLabel(cur.period)} để kéo một case của tháng khác vào biên bản này. Có lịch sử và hoàn tác.`" :busy="busy" @close="moving=false">
     <div class="frm bi-create-frm"><label>Mã đơn *<input v-model="move.order" placeholder="VD: AT-478809678"/></label><label>Ghi nhận vào kỳ *<BiSelect v-model="move.period" label="Ghi nhận vào kỳ" :options="months.map(m=>({value:m,label:monthLabel(m)}))"/></label><label class="wide">Lý do *<input v-model="move.note" maxlength="500" placeholder="VD: đối tác ghi nhận ở kỳ tháng 9"/></label></div>
     <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="moving=false">Hủy</button><button type="button" class="pay-btn" :disabled="busy||!move.order.trim()||!move.note.trim()" @click="doMove">Chuyển kỳ</button></template>
    </BiDialog>
    <section class="bi-exc"><h4>Dòng điều chỉnh tiền</h4>
     <BiDialog v-if="adjusting" title="Thêm điều chỉnh tiền" sub="Tiền sai do giải ngân sai hoặc đối tác điều chỉnh: số dương cộng thêm, số âm trừ bớt vào số hệ thống ghi nhận của biên bản." :busy="busy" @close="adjusting=false">
      <div class="frm bi-create-frm"><label>Số tiền * (âm để trừ)<input v-model="adjust.amount" inputmode="numeric" placeholder="VD: -250.000 hoặc 120.000"/></label><label>Mã đơn (nếu có)<input v-model="adjust.order" placeholder="VD: AT-479925665"/></label><label class="wide">Lý do *<input v-model="adjust.note" maxlength="500" placeholder="VD: giải ngân sai số tiền case AT-479925665"/></label></div>
      <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="adjusting=false">Hủy</button><button type="button" class="pay-btn" :disabled="busy||!adjust.amount.trim()||!adjust.note.trim()" @click="doAdjust">Thêm điều chỉnh</button></template>
     </BiDialog>
     <div class="bi-cols-bar"><BiColumns :cols="adjCols"/></div>
     <table class="v-table">
<thead><tr><th v-for="c in adjCols.shown" :key="c.key" :class="c.cls">{{c.label}}</th><th/></tr></thead>
<tbody>
<tr v-for="a in detail?.adjustments||[]" :key="a.id"><template v-for="c in adjCols.shown" :key="c.key">
<td v-if="c.key==='created_at'">{{day(a.created_at)}}</td>
<td v-else-if="c.key==='order'">{{a.order||'—'}}</td>
<td v-else-if="c.key==='note'">{{a.note}}</td>
<td v-else-if="c.key==='amount'" class="n" :class="{warn:a.amount<0}">{{a.amount>0?'+':''}}{{full(a.amount)}}</td>
</template><td><button v-if="cur.status!=='confirmed'&&cur.status!=='locked'" type="button" class="del" :aria-label="`Bỏ điều chỉnh ${a.note}`" @click="dropAdjust(a)"><Trash2 :size="14"/></button></td></tr>
<tr v-if="!(detail?.adjustments||[]).length"><td :colspan="adjCols.colspan(1)" class="v-empty">Chưa có dòng điều chỉnh.</td></tr>
</tbody>
<tfoot v-if="(detail?.adjustments||[]).length"><tr><template v-for="c in adjCols.shown" :key="c.key">
<td v-if="c.key==='amount'" class="n">{{full((detail?.adjustments||[]).reduce((n,a)=>n+a.amount,0))}}</td>
<td v-else-if="c.key===adjLabelKey">Tổng điều chỉnh (đã tính vào Phải thu theo hệ thống)</td>
<td v-else/>
</template><td/></tr></tfoot></table>
    </section>
   </template>
   <div v-else class="bi-document-files"><a v-for="f in cur.files||[]" :key="f.id" :href="fileUrl(f.id)" target="_blank" rel="noopener"><Paperclip :size="16"/><span>{{f.name}}</span><small>{{Math.ceil(f.size/1024)}} KB</small></a><p v-if="!cur.files?.length" class="v-empty">Chưa có chứng từ đính kèm.</p><label class="add">+ Tải biên bản đã ký / hóa đơn<input type="file" accept=".pdf,.png,.jpg,.jpeg,.webp,.xlsx,.docx" @change="attach"/></label></div>
   <footer class="bi-document-actions"><span class="bi-muted">{{cur.updated_at?'Cập nhật '+new Date(cur.updated_at).toLocaleString('vi-VN'):''}}</span><div><button v-if="cur.status!=='locked'" type="button" class="ghost-btn" :disabled="busy||!draft.dirty.value" @click="save()"><Save :size="14"/>Lưu thay đổi</button><button v-if="cur.status==='sent'" type="button" class="ghost-btn" :disabled="busy" @click="save('draft')">Về nháp</button><button v-if="cur.status==='confirmed'" type="button" class="ghost-btn" :disabled="busy" @click="save('sent')">Về đã gửi</button><button v-if="cur.status==='draft'" type="button" class="pay-btn" :disabled="busy" @click="save('sent')">Đã gửi đối tác</button><button v-if="cur.status==='sent'" type="button" class="pay-btn" :disabled="busy" @click="save('confirmed')">Đối tác xác nhận</button><button v-if="cur.status==='confirmed'" type="button" class="pay-btn" :disabled="busy" @click="save('locked')">Chốt biên bản</button><button v-if="cur.status==='locked'" type="button" class="ghost-btn" :disabled="busy" @click="unlock">Mở chốt</button><button v-if="(cur.status==='confirmed'||cur.status==='locked')&&openLeft>0" type="button" class="pay-btn" :disabled="busy||draft.dirty.value" :title="draft.dirty.value?'Lưu thay đổi trước':''" @click="receive">Ghi nhận tiền về</button></div></footer>
  </div>
  </BiDialog>
  <BiDialog v-if="openId&&!cur" title="Biên bản đối soát" @close="closeDocument">
   <BiSkeleton v-if="statements.isPending.value" /><p v-else class="bi-notice is-error" role="alert">{{statements.isError.value?(statements.error.value as Error).message:'Biên bản không còn trong danh sách.'}}<button type="button" class="link-btn" @click="closeDocument">Về danh sách</button></p>
  </BiDialog>
 </div>
<BiDialog v-if="rcv.open&&cur" :title="`Ghi nhận tiền về: ${cur.partner} kỳ ${monthLabel(cur.period)}`" sub="Ghi khoản đối tác đã chuyển cho biên bản này. Đã nhận của biên bản = tổng các khoản ghi ở đây." :busy="busy" @close="rcv.open=false">
   <p class="rcv-sum"><span>Số tiền sẽ ghi nhận</span><b>{{full(receiveNow.total)}} đ</b></p>
   <p class="bi-muted">= thực nhận sau VAT {{full(cur.tax_base||0)}} đ − đã ghi nhận {{full(cur.received||0)}} đ (đối soát chốt {{full(cur.partner_amount||0)}} đ, VAT {{full(cur.vat_amount||0)}} đ)</p>
   <div class="frm rcv-frm"><label>Mã thanh toán *<input v-model="rcv.ref" maxlength="120" placeholder="Mã giao dịch trên sao kê ngân hàng"/></label><label>Ngày tiền về *<input v-model="rcv.day" type="date" :max="todayVN()"/></label></div>
   <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="rcv.open=false">Hủy</button><button type="button" class="pay-btn" :disabled="busy||!rcv.ref.trim()||!rcv.day" @click="confirmReceive">Ghi nhận</button></template>
  </BiDialog>
<BiCaseDetail v-if="caseOpen" :id="caseOpen.conversion_id" :title="caseOpen.order||caseOpen.conversion_id.slice(0,8)" :fields="[{label:'Chiến dịch',value:caseOpen.campaign_code},{label:'Publisher',value:caseOpen.sale_name||'Chưa gán'},{label:'Giá trị đơn',value:full(caseOpen.sale_amount)},{label:'Hệ số HH',value:pctOf(caseOpen.owed,caseOpen.sale_amount)},{label:'Hệ thống ghi nhận',value:full(caseOpen.owed)},{label:'Chi thành viên',value:full(caseOpen.member_amount||0)},{label:'Tỷ lệ nhận',value:pctOf(caseOpen.member_amount||0,caseOpen.sale_amount)}]" @close="caseOpen=null"/>
</template>
<style>
.bi-timeline{list-style:none;margin:0;padding:8px 0}.bi-timeline li{display:grid;grid-template-columns:150px 1fr;gap:14px;padding:10px 0 10px 14px;border-left:2px solid #E1DFDD;position:relative}.bi-timeline li::before{content:'';position:absolute;left:-6px;top:15px;width:10px;height:10px;border-radius:50%;background:#F2C811;border:2px solid #fff}.bi-timeline time{font-size:12px;color:#605e5c}.bi-timeline p{margin:2px 0 0}.bi-hist-sum{padding:10px 0;font-weight:600;color:#252423}.bi-muted{font-size:12px;color:#605e5c;line-height:1.6}.bi-undone td{color:#A19F9D}.bi-moved{margin-left:6px;padding:0 6px;border-radius:2px;background:#FFF4CE;color:#8A6100;font-size:11px}.bi-exc{display:grid;gap:8px;margin:14px 0 4px;padding:12px;border:1px solid #E1DFDD;background:#fff}.bi-exc h4{margin:0;font-size:14px;font-weight:600;color:#252423!important}.bi-exc input{height:30px;padding:0 8px;border:1px solid #8A8886;border-radius:2px;font:inherit}.bi-exc .bi-exc__note{flex:1;min-width:260px}.bi-exc .warn{color:#A4262C}.bi-statements .v-h{flex-wrap:wrap;gap:16px}.bi-statements button .lucide{flex:none}.bi-statements button:has(.lucide){display:inline-flex;align-items:center;gap:6px}.bi-statements h2{color:#252423!important;margin:8px 0;font-size:21px;font-weight:600}.bi-document-filters{display:flex;gap:10px;align-items:center;flex-wrap:wrap;padding:12px 0}.bi-document-filters input[type=search]{min-width:240px;height:32px;padding:6px 10px;border:1px solid #a19f9d;border-radius:0}.bi-document-filters .bi-select-wrap{width:190px}.bi-notice{display:flex;align-items:center;gap:12px;padding:12px 14px;border:1px solid #d2d0ce;background:#f3f2f1;font-size:12px;line-height:1.6}.bi-notice.is-error{border-color:#f1bbbc;background:#fdf3f4;color:#a4262c}.bi-notice.is-warning{border-color:#e8d293;background:#fffbeb;color:#805b10}.bi-changed{display:block;color:#a76c00;font-size:10px;margin-top:3px}.bi-doc-head{display:flex;align-items:center;justify-content:space-between;gap:16px;padding-bottom:12px;border-bottom:1px solid #edebe9}.bi-document-totals{display:grid;grid-template-columns:repeat(6,minmax(0,1fr));gap:12px;padding:8px 0 12px}.bi-document-totals article{padding:14px 16px;border:1px solid #e1dfdd;display:grid;gap:8px}.bi-document-totals span{font-size:11px;color:#605e5c}.bi-document-totals b{font-size:22px;font-weight:600}
.bi-document-totals small{font-size:12px;color:#605e5c}.bi-document-totals small.warn,.v-table td.warn{color:#A4262C}
.bi-docno{display:block;font-weight:400}.bi-wait{text-align:center;font-style:italic}.bi-document-tabs{display:flex;gap:20px;border-bottom:1px solid #e1dfdd}.bi-document-tabs button{border:0;background:transparent;border-bottom:3px solid transparent;padding:10px 4px}.bi-document-tabs button.is-on{border-bottom-color:#f2c811;font-weight:600}.bi-document-tabs small{padding:2px 6px;margin-left:5px;background:#f3f2f1;color:#605e5c}.bi-statement-cases{max-height:calc(100dvh - 730px);min-height:180px;overflow:auto}.bi-document-case-total{padding:6px 8px}.bi-invoice-form{border:0;margin:0;padding:16px 0!important}.bi-invoice-form:disabled{opacity:.8}.bi-document-files{min-height:180px;padding:18px;display:flex;gap:12px;flex-direction:column}.bi-document-files>a{display:flex;align-items:center;gap:12px;padding:12px;border:1px solid #e1dfdd;color:#0f6cbd}.bi-document-files small{margin-left:auto;color:#605e5c}.bi-document-actions{display:flex;justify-content:space-between;align-items:center;gap:12px;padding:14px 0 0;border-top:1px solid #e1dfdd;background:#fff}.bi-document-actions>div{display:flex;gap:8px}.bi-dirty{font-size:11px;color:#9a6700;margin-left:10px}.bi-unassigned{color:#a76c00;background:#fff4ce;padding:3px 6px;border-radius:2px}
.rcv-dlg{position:fixed;inset:0;z-index:950;display:grid;place-items:center;background:#ffffff66;font-family:"Segoe UI",Arial,sans-serif}
.rcv-dlg__card{width:min(560px,calc(100vw - 32px));padding:20px 24px 22px;border-radius:2px;background:#fff;color:#252423;box-shadow:0 25.6px 57.6px #00000038,0 4.8px 14.4px #0000002e}
.rcv-dlg__card h3{margin:0 0 12px;font-size:18px;font-weight:600;color:#252423!important}
.bi-exc-acts{display:flex;gap:8px;margin:12px 0}
.bi-create-frm{grid-template-columns:1fr 1fr!important}.bi-create-frm label.wide{grid-column:1/-1}
.rcv-sum{display:flex;justify-content:space-between;align-items:baseline;margin:0;padding:10px 12px;background:#F3F2F1}.rcv-sum b{font-size:20px}
.rcv-frm{grid-template-columns:1fr 1fr!important;margin-top:12px}
.rcv-dlg__card footer{display:flex;justify-content:flex-end;gap:8px;margin-top:18px}
</style>
