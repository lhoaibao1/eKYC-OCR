<script setup lang="ts">
import { useQuery,useQueryClient } from '@tanstack/vue-query'
import BiSelect from './BiSelect.vue'
import { api } from '~/lib/api/client'
import { toast } from '~/stores/toast'
const props=defineProps<{ids:string[]}>(),emit=defineEmits<{assigned:[]}>()
const owner=useBiOwner(),client=useQueryClient()
const people=useQuery({queryKey:computed(()=>['/api/v1/tenant/reconcile/publishers',owner.value]),queryFn:()=>api<{data:{id:string;name:string;code:string}[]}>('/api/v1/tenant/reconcile/publishers')})
const publisher=ref(''),busy=ref(false)
async function assign(){if(!publisher.value||!props.ids.length)return
 const person=people.data.value?.data.find(p=>p.id===publisher.value);const name=person?`${person.code||''} · ${person.name}`:''
 if(!await askConfirm({kind:'money',title:`Gán ${props.ids.length} case chưa có Publisher cho ${name}? HUB và báo cáo sẽ dùng cùng kết quả này.`,ok:'Gán Publisher'}))return
 busy.value=true;try{const result=await api<{data:{updated:number}}>('/api/v1/tenant/reconcile/assign',{method:'POST',body:{publisher_id:publisher.value,conversion_ids:props.ids}});await client.invalidateQueries({predicate:q=>String(q.queryKey[0]).includes('reconcile')||String(q.queryKey[0]).includes('finance/statements')||String(q.queryKey[0]).includes('conversions')||String(q.queryKey[0]).includes('leads')});toast({tone:'success',title:`Đã gán ${result.data.updated} case và cập nhật HUB`});emit('assigned')}catch(e){toast({tone:'error',title:(e as Error).message})}finally{busy.value=false}}
</script>
<template><div class="bi-assign"><span>{{ids.length}} case chưa gán được chọn</span><BiSelect v-model="publisher" label="Publisher nhận case" placeholder="Tìm tên hoặc mã Publisher" :options="(people.data.value?.data||[]).map(p=>({value:p.id,label:`${p.code||''} · ${p.name}`}))"/><button type="button" class="pay-btn" :disabled="busy||!publisher||!ids.length||ids.length>500" @click="assign">{{busy?'Đang gán…':'Gán Publisher'}}</button><span v-if="ids.length>500">Chọn tối đa 500 case mỗi lượt.</span><span v-if="people.isError.value" role="alert">{{(people.error.value as Error)?.message}}</span></div></template>
<style>.bi-assign{display:flex;align-items:center;gap:12px;padding:12px;background:#f3f2f1;border:1px solid #e1dfdd;flex-wrap:wrap}.bi-assign .bi-select-wrap{width:300px}</style>
