<script setup lang="ts">
import { ChevronDown, Eraser, Search } from 'lucide-vue-next'
import { PopoverContent, PopoverPortal, PopoverRoot, PopoverTrigger } from 'reka-ui'
import { fold } from '~/lib/fold'
export type SlicerOption={value:string;label:string;count?:number}
const model=defineModel<string[]>({default:()=>[]})
const props=withDefaults(defineProps<{label:string;options:SlicerOption[];multiple?:boolean;clearable?:boolean;disabled?:boolean;placeholder?:string}>(),{multiple:true,clearable:true,disabled:false,placeholder:'Tất cả'})
const open=ref(false),search=ref('')
const filtered=computed(()=>props.options.filter(o=>fold(o.label).includes(fold(search.value.trim()))))
const allChecked=computed(()=>props.options.length>0&&props.options.every(o=>model.value.includes(o.value)))
const someChecked=computed(()=>model.value.length>0&&!allChecked.value)
const summary=computed(()=>!model.value.length?props.placeholder:allChecked.value&&props.multiple?'Tất cả':model.value.map(value=>props.options.find(o=>o.value===value)?.label||value).join(', '))
function toggle(value:string){if(!props.multiple){model.value=[value];open.value=false;return}model.value=model.value.includes(value)?model.value.filter(v=>v!==value):[...model.value,value]}
function selectAll(){model.value=allChecked.value?[]:props.options.map(o=>o.value)}
watch(open,()=>search.value='')
</script>
<template>
  <div class="bi-slicer">
    <div class="bi-slicer__label"><span>{{label}}</span><button v-if="clearable&&model.length" type="button" :aria-label="`Xóa bộ lọc ${label}`" :disabled="disabled" @click="model=[]"><Eraser :size="13"/></button></div>
    <PopoverRoot v-model:open="open"><PopoverTrigger class="bi-slicer__trigger" :disabled="disabled" :aria-label="`${label}: ${summary}`"><span>{{summary}}</span><ChevronDown :size="13"/></PopoverTrigger>
      <PopoverPortal><PopoverContent class="bi-slicer-pop" align="start" :side-offset="2" :collision-padding="12" :aria-label="`Bộ lọc ${label}`">
        <label class="bi-slicer-pop__search"><Search :size="14"/><input v-model="search" type="search" :aria-label="`Tìm ${label}`" placeholder="Tìm kiếm" autocomplete="off"/></label>
        <label v-if="multiple" class="bi-slicer-pop__option bi-slicer-pop__all"><input type="checkbox" :checked="allChecked" :indeterminate="someChecked" :disabled="!options.length" @change="selectAll"/><span>Chọn tất cả</span></label>
        <div class="bi-slicer-pop__list"><label v-for="option in filtered" :key="option.value" class="bi-slicer-pop__option"><input type="checkbox" :checked="model.includes(option.value)" @change="toggle(option.value)"/><span>{{option.label}}</span><small v-if="option.count!==undefined">{{option.count.toLocaleString('vi-VN')}}</small></label><p v-if="!filtered.length" class="bi-slicer-pop__empty">{{options.length?'Không có kết quả phù hợp.':'Chưa có dữ liệu.'}}</p></div>
      </PopoverContent></PopoverPortal>
    </PopoverRoot>
  </div>
</template>
<style>
.bi-slicer{font-family:"Segoe UI",Arial,sans-serif;min-width:0;color:#252423;color-scheme:light}.bi-slicer__label{height:25px;display:flex;align-items:center;justify-content:space-between;gap:8px;font-size:12px;font-weight:600}.bi-slicer__label>button{display:grid;place-items:center;padding:3px;border:0;background:none;color:#605e5c;cursor:pointer}.bi-slicer__trigger{display:flex!important;align-items:center;justify-content:space-between;gap:12px;width:100%;min-width:0;height:32px!important;padding:0 9px!important;background:#fff!important;color:#323130!important;border:1px solid #a19f9d!important;border-radius:0!important;font:12px "Segoe UI",Arial,sans-serif!important;text-align:left;cursor:pointer}.bi-slicer__trigger>span{white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0}.bi-slicer__trigger svg{flex:none}.bi-slicer__trigger:hover{border-color:#323130!important}.bi-slicer__trigger:focus-visible,.bi-slicer-pop input:focus-visible{outline:2px solid #118dff;outline-offset:2px}.bi-slicer-pop{z-index:1800;background:#fff;color:#252423;border:1px solid #a19f9d;box-shadow:0 3px 9px #0003;padding:0;width:max(230px,var(--reka-popper-anchor-width));max-width:min(360px,calc(100vw - 24px));font:12px/1.5 "Segoe UI",Arial,sans-serif;color-scheme:light;outline:none}.bi-slicer-pop *{box-sizing:border-box}.bi-slicer-pop__search{display:flex;align-items:center;gap:6px;margin:8px;border:1px solid #a19f9d;min-height:29px;padding:4px 7px;color:#605e5c}.bi-slicer-pop__search input{min-width:0;width:100%;border:0;background:transparent;outline:none;color:#252423;font:12px "Segoe UI",Arial,sans-serif}.bi-slicer-pop__list{max-height:258px;overflow:auto;padding-bottom:5px;overscroll-behavior:contain}.bi-slicer-pop__option{display:flex;align-items:center;gap:8px;min-height:31px;padding:6px 11px;cursor:pointer}.bi-slicer-pop__option:hover{background:#f3f2f1}.bi-slicer-pop__option>input{width:14px;height:14px;accent-color:#252423;flex:none;margin:0}.bi-slicer-pop__option>span{min-width:0;overflow-wrap:anywhere;flex:1}.bi-slicer-pop__option>small{color:#8a8886;font-size:10px}.bi-slicer-pop__all{border-bottom:1px solid #edebe9;margin-bottom:3px}.bi-slicer-pop__empty{margin:10px;color:#605e5c;font-size:12px}
</style>
