<script setup lang="ts">
import { Check, Copy } from 'lucide-vue-next'
import { defineComponent, h } from 'vue'
const props=defineProps<{content:string}>()
const copied=ref(-1)
let reset:ReturnType<typeof setTimeout>|undefined
function safeLink(value:string){
  if(/[\u0000-\u0020\\]/.test(value))return ''
  if(/^\/(?!\/)/.test(value))return value
  try { const url=new URL(value);return ['https:','http:'].includes(url.protocol)?url.href:'' }catch{return ''}
}
// Vue text nodes escape model output; no HTML from a response is inserted into the document.
const Inline=defineComponent({props:{text:{type:String,required:true}},setup(p){return()=>{
  const nodes=[];const pattern=/(`[^`\n]+`|\*\*[^*\n]+\*\*|\[[^\]\n]+\]\([^\s)]+\))/g
  let start=0
  for(const match of p.text.matchAll(pattern)){
    if(match.index!>start)nodes.push(p.text.slice(start,match.index))
    const token=match[0]
    if(token.startsWith('`'))nodes.push(h('code',token.slice(1,-1)))
    else if(token.startsWith('**'))nodes.push(h('strong',token.slice(2,-2)))
    else {const link=/^\[([^\]]+)\]\((.+)\)$/.exec(token)!;const href=safeLink(link[2]!);nodes.push(href?h('a',{href,target:'_blank',rel:'noopener noreferrer'},link[1]):link[1])}
    start=match.index!+token.length
  }
  nodes.push(p.text.slice(start));return h('span',nodes)
}}})
type Block={kind:'code';text:string;language:string}|{kind:'heading';text:string;level:number}|{kind:'paragraph'|'quote';text:string}|{kind:'list';items:string[];ordered:boolean}|{kind:'table';head:string[];rows:string[][]}
const blocks=computed<Block[]>(()=>{
  const out:Block[]=[];const lines=props.content.replace(/\r\n/g,'\n').split('\n');let i=0
  const cells=(s:string)=>s.trim().replace(/^\|/,'').replace(/\|$/,'').split('|').map(c=>c.trim())
  const special=(s:string)=>/^\s*(```|~~~|#{1,6}\s|[-*+]\s|\d+\.\s|>\s)/.test(s)
  while(i<lines.length){
    const line=lines[i]!
    if(!line.trim()){i++;continue}
    const fence=/^\s*(```|~~~)([^\s]*)/.exec(line)
    if(fence){const text:string[]=[];i++;while(i<lines.length&&!lines[i]!.trimStart().startsWith(fence[1]!))text.push(lines[i++]!);if(i<lines.length)i++;out.push({kind:'code',text:text.join('\n'),language:fence[2]||'text'});continue}
    const heading=/^\s*(#{1,6})\s+(.+)$/.exec(line)
    if(heading){out.push({kind:'heading',level:Math.min(heading[1]!.length+1,6),text:heading[2]!});i++;continue}
    if(line.includes('|')&&/^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)+\|?\s*$/.test(lines[i+1]||'')){
      const head=cells(line),rows:string[][]=[];i+=2;while(i<lines.length&&lines[i]!.includes('|')&&lines[i]!.trim())rows.push(cells(lines[i++]!));out.push({kind:'table',head,rows});continue
    }
    const list=/^\s*([-*+]|\d+\.)\s+(.+)$/.exec(line)
    if(list){const ordered=/^\d/.test(list[1]!);const items:string[]=[];while(i<lines.length){const row=/^\s*([-*+]|\d+\.)\s+(.+)$/.exec(lines[i]!);if(!row||/^\d/.test(row[1]!)!==ordered)break;items.push(row[2]!);i++}out.push({kind:'list',items,ordered});continue}
    if(/^\s*>/.test(line)){const rows:string[]=[];while(i<lines.length&&/^\s*>/.test(lines[i]!))rows.push(lines[i++]!.replace(/^\s*>\s?/,''));out.push({kind:'quote',text:rows.join('\n')});continue}
    const paragraph=[line];i++
    while(i<lines.length&&lines[i]!.trim()&&!special(lines[i]!)&&!(lines[i]!.includes('|')&&/^\s*\|?\s*:?-{3,}/.test(lines[i+1]||'')))paragraph.push(lines[i++]!)
    out.push({kind:'paragraph',text:paragraph.join('\n')})
  }
  return out
})
async function copyCode(text:string,index:number){try{await navigator.clipboard.writeText(text);copied.value=index;if(reset)clearTimeout(reset);reset=setTimeout(()=>copied.value=-1,1800)}catch{copied.value=-1}}
onBeforeUnmount(()=>{if(reset)clearTimeout(reset)})
</script>
<template><div class="ember-markdown">
  <template v-for="(block,index) in blocks" :key="index">
    <div v-if="block.kind==='code'" class="ember-code"><header><span>{{block.language}}</span><button type="button" :aria-label="copied===index?'Đã sao chép mã':'Sao chép mã'" @click="copyCode(block.text,index)"><Check v-if="copied===index" :size="13"/><Copy v-else :size="13"/>{{copied===index?'Đã chép':'Sao chép'}}</button></header><pre tabindex="0"><code>{{block.text}}</code></pre></div>
    <component :is="`h${block.level}`" v-else-if="block.kind==='heading'"><Inline :text="block.text"/></component>
    <component :is="block.ordered?'ol':'ul'" v-else-if="block.kind==='list'"><li v-for="(item,n) in block.items" :key="n"><Inline :text="item"/></li></component>
    <div v-else-if="block.kind==='table'" class="ember-table" tabindex="0" role="region" aria-label="Bảng trong câu trả lời"><table><thead><tr><th v-for="(cell,n) in block.head" :key="n"><Inline :text="cell"/></th></tr></thead><tbody><tr v-for="(row,n) in block.rows" :key="n"><td v-for="(_,col) in block.head" :key="col"><Inline :text="row[col]||''"/></td></tr></tbody></table></div>
    <blockquote v-else-if="block.kind==='quote'"><Inline :text="block.text"/></blockquote>
    <p v-else><Inline :text="block.text"/></p>
  </template>
</div></template>
<style scoped>
.ember-markdown{min-width:0;line-height:1.8;overflow-wrap:anywhere;font-size:14px}.ember-markdown>:first-child{margin-top:0}.ember-markdown>:last-child{margin-bottom:0}.ember-markdown p{margin:0 0 14px;white-space:pre-wrap}.ember-markdown :is(h2,h3,h4,h5,h6){font-size:15px;font-weight:600;margin:22px 0 9px;color:inherit!important;line-height:1.5}.ember-markdown h2{font-size:19px}.ember-markdown h3{font-size:17px}.ember-markdown ul,.ember-markdown ol{padding-left:22px;margin:10px 0 16px;list-style:disc}.ember-markdown ol{list-style:decimal}.ember-markdown li{margin:6px 0}.ember-markdown :deep(strong){font-weight:600}.ember-markdown :deep(a){color:var(--ec-link);text-decoration:underline;text-underline-offset:3px}.ember-markdown :deep(span>code){font-size:.88em;background:var(--ec-hover);padding:2px 5px;border-radius:5px;font-family:ui-monospace,monospace}.ember-markdown blockquote{border-left:2px solid var(--ec-border);padding:6px 14px;margin:14px 0;color:var(--ec-muted);white-space:pre-wrap}.ember-code{border:1px solid var(--ec-border);border-radius:12px;overflow:hidden;margin:16px 0;background:var(--ec-code)}.ember-code header{display:flex;align-items:center;justify-content:space-between;padding:7px 12px;border-bottom:1px solid var(--ec-border);color:var(--ec-muted);font:11px ui-monospace,monospace}.ember-code button{display:flex;align-items:center;gap:5px;border:0;background:transparent;color:inherit;font:inherit;min-height:28px;cursor:pointer}.ember-code pre{margin:0;padding:15px;overflow:auto;max-width:100%;font:12px/1.8 ui-monospace,monospace;tab-size:2}.ember-table{overflow:auto;border:1px solid var(--ec-border);border-radius:12px;margin:16px 0}.ember-table table{border-collapse:collapse;min-width:100%;font-size:12px}.ember-table th,.ember-table td{padding:9px 12px;text-align:left;border-bottom:1px solid var(--ec-border);min-width:100px}.ember-table th{font-weight:600;background:var(--ec-hover)}.ember-table tr:last-child td{border-bottom:0}
</style>
