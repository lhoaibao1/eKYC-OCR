<script setup lang="ts">
import EmberChat from "./EmberChat.vue"
import EmberAvatar from "./EmberAvatar.vue"
import { X, Minus, Maximize2, Minimize2 } from 'lucide-vue-next'
const {session,tenant}=useAccess()
const route=useRoute()
const open=useState('ember-open',()=>false)
const expanded=useState('ember-expanded',()=>true)
const voiceMode=useState('ember-voice-mode',()=>false)
const chat=ref<{stop:()=>void}|null>(null)
const eligible=computed(()=>!!session.user && tenant.loaded && !/^\/(auth|control|dk|econtract|xac-thuc)(\/|$)/.test(route.path))
const position=ref({x:0,y:240})
const viewport=ref({width:1000,height:800,top:0})
let start:{x:number;y:number;px:number;py:number}|null=null
let dragged=false
function measure(){viewport.value={width:window.innerWidth,height:window.visualViewport?.height||window.innerHeight,top:window.visualViewport?.offsetTop||0};position.value.x=Math.max(8,Math.min(position.value.x,viewport.value.width-64));position.value.y=Math.max(16,Math.min(position.value.y,viewport.value.height-80))}
const panelStyle=computed(()=>{const v=viewport.value;if(v.width<=600)return {width:v.width+'px',height:v.height+'px',top:v.top+'px',right:'0px'};const width=Math.min(expanded.value?1120:480,v.width-40);const height=Math.min(expanded.value?820:720,v.height-40);return {width:width+'px',height:height+'px',top:(v.top+Math.max(20,(v.height-height)/2))+'px',right:(expanded.value?Math.max(20,(v.width-width)/2):20)+'px'}})
function down(e:PointerEvent){if(e.button!==0)return;start={x:e.clientX,y:e.clientY,px:position.value.x,py:position.value.y};dragged=false;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)}
function move(e:PointerEvent){if(!start)return;const dx=e.clientX-start.x,dy=e.clientY-start.y;if(Math.hypot(dx,dy)>6)dragged=true;if(dragged){position.value={x:Math.max(8,Math.min(start.px+dx,viewport.value.width-64)),y:Math.max(16,Math.min(start.py+dy,viewport.value.height-80))}}}
function up(){if(!start)return;start=null;if(dragged)localStorage.setItem('ember-position',JSON.stringify({side:position.value.x<viewport.value.width/2?'left':'right',fraction:position.value.y/viewport.value.height}));else open.value=!open.value}
function close(){open.value=false;chat.value?.stop()}
function key(e:KeyboardEvent){if(e.key==='Escape'&&!e.defaultPrevented)close()}
function trapDock(e:KeyboardEvent){if(e.key!=='Tab'||e.defaultPrevented)return;const nodes=[...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('button:not(:disabled),a[href],input:not(:disabled),textarea:not(:disabled),select:not(:disabled),[tabindex="0"]')].filter(el=>el.getClientRects().length);const first=nodes[0],last=nodes.at(-1);if(e.shiftKey&&document.activeElement===first){last?.focus();e.preventDefault()}else if(!e.shiftKey&&document.activeElement===last){first?.focus();e.preventDefault()}}
watch(open,async value=>{await nextTick();if(value)document.querySelector<HTMLElement>('.ember-panel .ec-header button')?.focus();else document.querySelector<HTMLElement>('.ember-bubble')?.focus()})
watch(eligible,v=>{if(!v)close()})
watch(()=>route.path,()=>{chat.value?.stop()})
onMounted(()=>{measure();try{const p=JSON.parse(localStorage.getItem('ember-position')||'null');position.value={x:p?.side==='left'?12:window.innerWidth-76,y:p?.fraction?viewport.value.height*p.fraction:viewport.value.height-(viewport.value.width<=767?250:150)}}catch{position.value.x=window.innerWidth-76}measure();window.addEventListener('resize',measure);window.visualViewport?.addEventListener('resize',measure);window.visualViewport?.addEventListener('scroll',measure);window.addEventListener('keydown',key)})
onBeforeUnmount(()=>{window.removeEventListener('resize',measure);window.visualViewport?.removeEventListener('resize',measure);window.visualViewport?.removeEventListener('scroll',measure);window.removeEventListener('keydown',key)})
</script>
<template>
  <ClientOnly><Teleport to="body"><div v-if="eligible" class="ember-dock">
    <button v-show="!open" type="button" class="ember-bubble" :style="{left:position.x+'px',top:position.y+'px'}" aria-label="Mở Trợ lý Ember" @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="start=null" @keydown.enter.prevent="open=true" @keydown.space.prevent="open=true"><EmberAvatar/><span>Ember</span></button>
    <section v-show="open" class="ember-panel" :class="{'ember-panel--voice':voiceMode}" :style="panelStyle" role="dialog" aria-modal="true" aria-label="Trợ lý Ember" @keydown="trapDock">
      <EmberChat ref="chat" :active="open"><template #window-actions>
        <button type="button" class="ec-icon ember-expand" :aria-label="expanded?'Thu nhỏ cửa sổ':'Mở rộng cửa sổ'" @click="expanded=!expanded"><Minimize2 v-if="expanded" :size="15"/><Maximize2 v-else :size="15"/></button>
        <button type="button" class="ec-icon ember-minimize" aria-label="Thu gọn Ember" @click="close"><Minus :size="17"/></button>
        <button type="button" class="ec-icon" aria-label="Đóng Ember" @click="close"><X :size="17"/></button>
      </template></EmberChat>
    </section>
  </div></Teleport></ClientOnly>
</template>
<style>
.ember-bubble{position:fixed;z-index:600;width:58px;height:64px;border:1px solid #39c8e96b;border-radius:22px;background:#082568;box-shadow:0 6px 24px #6e356738;cursor:grab;touch-action:none;user-select:none;display:flex;align-items:center;justify-content:center;flex-direction:column;padding:2px 7px;color:#e7f8ff}.ember-bubble .ember-avatar{width:44px;height:44px;border-radius:14px}.ember-bubble span{font-size:9px;font-weight:700;line-height:12px}.ember-bubble:active{cursor:grabbing}
.ember-panel{position:fixed;z-index:650;border:1px solid #8883;border-radius:17px;box-shadow:0 28px 100px #0007;background:#111;display:flex;overflow:hidden;max-width:calc(100vw - 40px);animation:ember-window-in .18s ease-out}.ember-panel .ec-header{gap:5px}.ember-panel .ec-header>.ec-icon{width:29px;height:29px}.ember-panel .ec-header>.ec-icon:first-child{margin-right:5px}.ember-panel .ec-header .ec-connection{margin-right:5px}.hub-pop.hub-list,[data-reka-popper-content-wrapper]:has(.hub-list){z-index:900!important}
@media(max-width:600px){.ember-panel{border:0;border-radius:0;max-width:100vw;box-shadow:none}.ember-panel .ec-root{padding-top:env(safe-area-inset-top,0px);padding-bottom:env(safe-area-inset-bottom,0px)}.ember-panel .ember-expand,.ember-panel .ember-minimize{display:none}.ember-panel .ec-header{gap:3px}}
@keyframes ember-window-in{from{opacity:0;transform:translateY(8px) scale(.99)}to{opacity:1;transform:none}}@media(prefers-reduced-motion:reduce){.ember-panel{animation:none}}
</style>
