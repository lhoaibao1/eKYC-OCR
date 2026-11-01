<script setup lang="ts">
import { useQuery,useQueryClient } from '@tanstack/vue-query'
import BiSelect from './BiSelect.vue'
import { api } from '~/lib/api/client'
import { toast } from '~/stores/toast'
// moved: how many of the chosen cases already have a Publisher — Gán lại then needs a reason (owner, 2026-11-01).
const props=defineProps<{ids:string[];moved?:number}>(),emit=defineEmits<{assigned:[]}>()
const owner=useBiOwner(),client=useQueryClient()
const people=useQuery({queryKey:computed(()=>['/api/v1/tenant/reconcile/publishers',owner.value]),queryFn:()=>api<{data:{id:string;name:string;code:string}[]}>('/api/v1/tenant/reconcile/publishers')})
const publisher=ref(''),busy=ref(false),reason=ref('')
async function assign(){if(!publisher.value||!props.ids.length)return
 const person=people.data.value?.data.find(p=>p.id===publisher.value);const name=person?`${person.code||''} · ${person.name}`:''
 if(props.moved&&!reason.value.trim())return toast({tone:'error',title:'Ghi lý do gán lại'})
 if(!await askConfirm({kind:'money',title:`${props.moved?'Gán lại':'Gán'} ${props.ids.length} case cho ${name}?`,body:props.moved?`${props.moved} case đang thuộc Publisher khác sẽ chuyển sang ${name}, hoa hồng chưa chi đi theo. Lý do: ${reason.value.trim()}`:'HUB và báo cáo sẽ dùng cùng kết quả này.',ok:props.moved?'Gán lại':'Gán Publisher'}))return
 busy.value=true;try{const result=await api<{data:{updated:number}}>('/api/v1/tenant/reconcile/assign',{method:'POST',body:{publisher_id:publisher.value,conversion_ids:props.ids,reason:reason.value.trim()}});await client.invalidateQueries({predicate:q=>String(q.queryKey[0]).includes('reconcile')||String(q.queryKey[0]).includes('finance/statements')||String(q.queryKey[0]).includes('conversions')||String(q.queryKey[0]).includes('leads')});toast({tone:'success',title:`Đã gán ${result.data.updated} case và cập nhật HUB`});reason.value='';emit('assigned')}catch(e){toast({tone:'error',title:(e as Error).message})}finally{busy.value=false}}
</script>
<template><div class="bi-assign"><span>{{ids.length}} case được chọn<template v-if="moved"> · {{moved}} case đang có Publisher (gán lại)</template></span><BiSelect v-model="publisher" label="Publisher nhận case" placeholder="Tìm tên hoặc mã Publisher" :options="(people.data.value?.data||[]).map(p=>({value:p.id,label:`${p.code||''} · ${p.name}`}))"/><input v-if="moved" v-model="reason" class="bi-assign__why" maxlength="500" placeholder="Lý do gán lại (bắt buộc)" aria-label="Lý do gán lại"/><button type="button" class="pay-btn" :disabled="busy||!publisher||!ids.length||ids.length>500||(!!moved&&!reason.trim())" @click="assign">{{busy?'Đang gán…':moved?'Gán lại':'Gán Publisher'}}</button><span v-if="ids.length>500">Chọn tối đa 500 case mỗi lượt.</span><span v-if="people.isError.value" role="alert">{{(people.error.value as Error)?.message}}</span></div></template>
<style>.bi-assign{display:flex;align-items:center;gap:12px;padding:12px;background:#f3f2f1;border:1px solid #e1dfdd;flex-wrap:wrap}.bi-assign .bi-select-wrap{width:300px}.bi-assign__why{width:260px;height:32px;padding:0 10px;border:1px solid #8a8886;border-radius:2px}</style>
