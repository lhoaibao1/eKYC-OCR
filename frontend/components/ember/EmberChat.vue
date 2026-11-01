<script setup lang="ts">
import EmberAvatar from "./EmberAvatar.vue"
import EmberMessage from "./EmberMessage.vue"
import "~/assets/ember-chat.css"
import { ArrowDown, ChevronDown, ChevronRight, ExternalLink, FileSpreadsheet, FolderOpen, Globe, Link2, Moon, PanelLeft, Search, Sparkles, Sun, UserRound, ShieldCheck } from 'lucide-vue-next'
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowUp, AudioLines, Bot, ChartNoAxesCombined, Check, Copy, History, LoaderCircle, Mic, MicOff, MessageSquareText, Pause, Play, Plus, Settings2, Square, X, Target, Trash2, Volume2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"

import { emberStream } from "~/lib/emberStream"
const props = defineProps<{ active: boolean }>()
type Source = { label: string; url: string; kind?: "download" | "tracking_link" | "web" }
type Message = { role: string; content: string; sources: Source[]; created_at?: number; stopped?: boolean }
type Thread = { id: string; title: string; mode: string; updated_at: number }
type Persona={name:string;short_name:string;gender:string;address:string;address_mode:"auto"|"anh"|"chi"|"name";greeting:string}
type Status = { persona?:Persona; enabled: boolean; configured: boolean; used: number; limit: number; unlimited?: boolean; management_url?: string; studio_connected?: boolean; can_configure: boolean }
type Campaign = { id: string; name: string }
const { can, tenant, session } = useAccess()
const queryClient=useQueryClient()
const sourceBusy=ref("")
const sourceCopied=ref("")
const ownerKey = computed(() => `${tenant.context?.tenant?.id || ""}:${session.user?.id || ""}:${tenant.context?.scope || ""}:${JSON.stringify(tenant.context?.permissions || {})}`)
const phone = usePhone()
const natural = useEmberSpeech()
type VoiceOption = {id:string;name:string;kind:string;online?:string}
const voices = useQuery({queryKey:["ember-voices"],queryFn:()=>api<{data:{ready:boolean;voices:VoiceOption[]}}>("/api/v1/tenant/ai/voices"),enabled:computed(()=>props.active)})
const campaignOptions = computed(()=>[{value:"",label:"Mọi chiến dịch"},...(camps.data.value?.data||[]).map(c=>({value:c.id,label:c.name}))])
const voiceOptions = computed(()=>(voices.data.value?.data.voices||[{id:"hoaimy",name:"Hoài My · Nữ Việt",kind:"female"}]).map(v=>({value:v.id,label:v.name})))
const emberContext=useState("ember-campaign",()=>"")
watch(emberContext,value=>{campaign.value=value})

watch(() => voices.data.value?.data.voices, list => { if(list?.length && !list.some(v=>v.id===natural.selected.value))natural.selected.value="hoaimy" })
let aborter: AbortController | null = null
const status = useQuery({ queryKey: computed(() => ["ai-status", ownerKey.value]), queryFn: () => api<{ data: Status }>("/api/v1/tenant/ai/status"), enabled: computed(()=>props.active) })
const threads = useQuery({ queryKey: computed(() => ["ai-threads", ownerKey.value]), queryFn: () => api<{ data: Thread[] }>("/api/v1/tenant/ai/conversations"), enabled: computed(()=>props.active) })
const camps = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Campaign[] }>("/api/v1/campaigns"), enabled: computed(() => props.active && can("campaigns.read")) })
const ready = computed(() => Boolean(status.data.value?.data.enabled && status.data.value.data.configured))
const persona=computed(()=>status.data.value?.data.persona)
const greeting=computed(()=>persona.value?.greeting||"Ember đây. Giao việc đi, rồi làm cho tới nơi nhé!")
const addressOptions=[{value:"auto",label:"Theo tên và giới tính hồ sơ"},{value:"anh",label:"Gọi là anh"},{value:"chi",label:"Gọi là chị"},{value:"name",label:"Chỉ gọi tên"}]
const addressMode=ref("auto"),personaBusy=ref(false)
watch(()=>persona.value?.address_mode,value=>{addressMode.value=value||"auto"},{immediate:true})
async function savePersona(){
 personaBusy.value=true;error.value=""
 try{await api("/api/v1/tenant/ai/persona",{method:"PUT",body:{address_mode:addressMode.value}});await status.refetch()}
 catch(e){error.value=e instanceof Error?e.message:"Chưa lưu được cách gọi."}finally{personaBusy.value=false}
}
async function greet(){
 natural.unlock();const owner=ownerKey.value
 await nextTick()
 if(!persona.value)await status.refetch()
 if(!props.active||owner!==ownerKey.value)return
 await natural.greet(greeting.value)
}

const modes = [
  { key: "coach", label: "Lên đơn & traffic", icon: Target, sub: "Hiểu offer, chọn đúng khách hàng, lên kế hoạch ra đơn." },
  { key: "analytics", label: "Phân tích", icon: ChartNoAxesCombined, sub: "Đọc số liệu của bạn và tìm việc cần cải thiện." },
  { key: "support", label: "Tư vấn & hỗ trợ", icon: Bot, sub: "Hướng dẫn HUB, kịch bản tư vấn và chăm sóc khách." },
]
const mode = ref("coach")
const campaign = ref(emberContext.value)
const route = useRoute()
if (typeof route.query.campaign === "string") campaign.value = route.query.campaign
watch(() => route.query.campaign, value => { if(typeof value === "string")campaign.value=value })
const selectedMode = computed(() => modes.find(m => m.key === mode.value) ?? modes[0]!)
const messages = ref<Message[]>([])
const current = ref("")
const text = ref("")
const busy = ref(false)
const loadingHistory = ref(false)
const showHistory = ref(false)
const voiceMode=useState("ember-voice-mode",()=>false)
const dockOpen=useState("ember-open",()=>false)
const showPreferences=ref(false)
const editingRecognized=ref(false)
const correction=ref("")
const error = ref("")
const copied = ref(-1)
const bottom = ref<HTMLElement | null>(null)
const input = ref<HTMLTextAreaElement | null>(null)
const shell=ref<HTMLElement|null>(null)
const feed=ref<HTMLElement|null>(null)
const shellWidth=ref(440)
const compact=computed(()=>shellWidth.value<720)
const threadSearch=ref('')
const composerMenu=ref(false)
const following=ref(true)
const theme=ref<'dark'|'light'>('dark')
const filteredThreads=computed(()=>(threads.data.value?.data||[]).filter(t=>t.title.toLocaleLowerCase('vi').includes(threadSearch.value.toLocaleLowerCase('vi').trim())))
const activeThread=computed(()=>(threads.data.value?.data||[]).find(t=>t.id===current.value))
const currentTitle=computed(()=>activeThread.value?.title||'Trợ lý Ember')
const campaignName=computed(()=>campaignOptions.value.find(c=>c.value===campaign.value)?.label||'Mọi chiến dịch')
const userName=computed(()=>session.user?.display_name||persona.value?.name||'Bạn')
const initials=computed(()=>userName.value.trim().split(/\s+/).slice(-2).map(n=>n[0]).join('').toLocaleUpperCase('vi'))
const suggestionIcons=[Target,ChartNoAxesCombined,Globe,Link2]
let resizeObserver:ResizeObserver|undefined
let turn=0
function toggleTheme(){theme.value=theme.value==='dark'?'light':'dark';try{localStorage.setItem('ember-chat-theme',theme.value)}catch{}}
function onFeedScroll(){const el=feed.value;if(el)following.value=el.scrollHeight-el.scrollTop-el.clientHeight<90}
function jumpToLatest(){following.value=true;void scroll()}
function composerKey(event:KeyboardEvent){if(event.key==='Enter'&&!event.shiftKey&&!event.isComposing){event.preventDefault();void send()}}
function timeLabel(value?:number){if(!value)return '';return new Intl.DateTimeFormat('vi-VN',{hour:'2-digit',minute:'2-digit'}).format(new Date(value<1e12?value*1000:value))}
function webURL(value:string){try{const url=new URL(value);return ['http:','https:'].includes(url.protocol)?url.href:''}catch{return ''}}
function sourceHost(value:string){try{return new URL(value).hostname.replace(/^www\./,'')}catch{return ''}}
function pickCampaign(id:string){if(busy.value)return;newChat();campaign.value=id;emberContext.value=id}
function useQuestion(message:Message){if(busy.value)return;text.value=message.content;void nextTick(()=>input.value?.focus())}
function localEscape(event:KeyboardEvent){if(event.key!=='Escape')return;if(showPreferences.value){showPreferences.value=false;event.preventDefault();event.stopPropagation()}else if(composerMenu.value){composerMenu.value=false;event.preventDefault();event.stopPropagation()}else if(compact.value&&showHistory.value){showHistory.value=false;event.preventDefault();event.stopPropagation()}}
function trapPanel(event:KeyboardEvent){if(event.key!=='Tab')return;const nodes=[...(event.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('button:not(:disabled),a[href],input:not(:disabled),[tabindex="0"]')].filter(e=>e.getClientRects().length);const first=nodes[0],last=nodes.at(-1);if(event.shiftKey&&document.activeElement===first){last?.focus();event.preventDefault()}else if(!event.shiftKey&&document.activeElement===last){first?.focus();event.preventDefault()}}
watch(text,()=>{void nextTick(()=>{if(input.value){input.value.style.height='auto';input.value.style.height=Math.min(input.value.scrollHeight,180)+'px'}})})
onMounted(()=>{
 try{const saved=localStorage.getItem('ember-chat-theme');if(saved==='light'||saved==='dark')theme.value=saved}catch{}
 let wasNarrow:boolean|undefined
 resizeObserver=new ResizeObserver(([entry])=>{if(!entry)return;shellWidth.value=entry.contentRect.width;const narrow=entry.contentRect.width<720;if(narrow!==wasNarrow){showHistory.value=!narrow;wasNarrow=narrow}})
 if(shell.value)resizeObserver.observe(shell.value)
})
onBeforeUnmount(()=>resizeObserver?.disconnect())
const starters = computed(() => mode.value === "analytics" ? ["Phân tích hiệu suất tháng này và so với kỳ trước.", "Xuất báo cáo theo User tháng này ra Excel.", "Vì sao đơn đã duyệt nhưng chưa thành số dư khả dụng?"] : mode.value === "support" ? ["Tra cứu thông tin mới trên web và dẫn nguồn giúp tôi.", "Tạo giúp tôi link cho chiến dịch đang chọn.", "Soạn kịch bản tư vấn khách đang phân vân, không hứa chắc chắn được duyệt.", "Tôi cần hỏi khách những gì trước khi giới thiệu chiến dịch?"] : ["Hướng dẫn tôi lên đơn đúng điều kiện chiến dịch đang chọn.", "Lên kế hoạch 7 ngày tạo traffic có nhu cầu thật cho chiến dịch.", "Tôi có click nhưng ít đơn. Cần kiểm tra những bước nào?", "Tạo giúp tôi link cho chiến dịch đang chọn."])
const voice = useAssistantVoice(async question => send(question, true), natural,()=>({campaign_id:campaign.value}))
watch(natural.playing, playing => { if(playing && voice.phase.value === "thinking")voice.phase.value="speaking" })
const voiceLabels = { idle: "Bấm micro để nói", listening: "Đang nghe", transcribing: "Đang nghe lại bản ghi", thinking: "Đang tìm câu trả lời", speaking: "Ember đang nói" }
const voiceLabel = computed(() => voice.paused.value ? "Đã tạm dừng" : voiceLabels[voice.phase.value])
const lastReply=computed(()=>[...messages.value].reverse().find(m=>m.role==="assistant")?.content||"")
watch(voice.review,review=>{if(review){correction.value=voice.recognized.value;editingRecognized.value=true}})
async function sourceAction(source:Source){
 error.value="";sourceBusy.value=source.url
 try{
  if(source.kind==="tracking_link"){
   await navigator.clipboard.writeText(source.url);sourceCopied.value=source.url;setTimeout(()=>sourceCopied.value="",2500);return
  }
  if(!/^\/api\/v1\/tenant\/ai\/reports\.xlsx\?/.test(source.url))throw new Error("Link báo cáo chưa hợp lệ.")
  const response=await fetch(source.url,{credentials:"include"})
  if(!response.ok){const data=await response.json().catch(()=>({}));throw new Error(data.error?.message||"Chưa tải được báo cáo trong quyền hiện tại.")}
  const blob=await response.blob(),url=URL.createObjectURL(blob),link=document.createElement("a")
  link.href=url;link.download=/filename="([^"]+)"/.exec(response.headers.get("content-disposition")||"")?.[1]||"ember-report.xlsx";document.body.append(link);link.click();link.remove();setTimeout(()=>URL.revokeObjectURL(url),2000)
 }catch(e){error.value=e instanceof Error?e.message:"Chưa thực hiện được thao tác."}finally{sourceBusy.value=""}
}
function openPreferences(){if(voiceMode.value){halt();voice.paused.value=true};if(compact.value)showHistory.value=false;composerMenu.value=false;showPreferences.value=true;void nextTick(()=>shell.value?.querySelector<HTMLElement>('.ec-preferences button')?.focus())}
function enterVoice(){showPreferences.value=false;voiceMode.value=true;editingRecognized.value=false;void voiceStart(true)}
function leaveVoice(){halt();voiceMode.value=false;editingRecognized.value=false}
function openKnowledge(){showPreferences.value=false;leaveVoice();dockOpen.value=false}
function togglePause(){if(voice.paused.value)void voiceStart(true);else {halt();voice.paused.value=true}}
function editRecognized(){halt();voice.paused.value=true;correction.value=voice.recognized.value;editingRecognized.value=true}
async function submitCorrection(){
 const fixed=correction.value.trim();if(!fixed||busy.value)return
 editingRecognized.value=false;voice.review.value=false;voice.error.value="";voice.recognized.value=fixed;voice.paused.value=false;voice.phase.value="thinking"
 const answer=await send(fixed,true)
 if(!props.active||!voiceMode.value||voice.paused.value)return
 voice.phase.value="idle";if(answer)void voice.start(true)
}

async function scroll() { await nextTick(); if(feed.value&&following.value)feed.value.scrollTop=feed.value.scrollHeight }
async function send(question = text.value, spoken = false): Promise<string> {
  const content = question.trim()
  if (!content || busy.value || loadingHistory.value || !ready.value) return ""
  error.value = ""
  composerMenu.value=false
  const requestOwner=ownerKey.value
  const requestTurn=++turn
  const live=()=>requestOwner===ownerKey.value&&requestTurn===turn
  busy.value = true
  text.value = ""
  following.value=true
  messages.value.push({ role: "user", content, sources: [],created_at:Date.now() })
  void scroll()
  try {
    aborter = new AbortController()
    if(spoken) natural.begin()
    const pending = { role: "assistant", content: "", sources: [] as Source[],created_at:Date.now() }
    messages.value.push(pending)
    const index = messages.value.length - 1
    const res = await emberStream({ thread_id: current.value, message: content, mode: mode.value, campaign_id: campaign.value, voice: spoken, stream: true }, aborter.signal, chunk => { if(!live())return;messages.value[index]!.content += chunk; if(spoken)natural.feed(chunk); void scroll() })
    if(!live())return ''
    current.value = res.thread_id
    if(spoken) { if(!messages.value[index]!.content)natural.feed(res.message.content); await natural.drain() }
    if(!live())return ''
    messages.value[index] = res.message
    if(res.message.sources?.some((s:Source)=>s.kind==="tracking_link"))void queryClient.invalidateQueries({predicate:q=>JSON.stringify(q.queryKey).includes("tracking")||JSON.stringify(q.queryKey).includes("membership")})
    void threads.refetch()
    return res.message.content
  } catch (e) {
    if(!live())return ''
    natural.stop()
    if(e instanceof Error&&e.name==='AbortError'){
      const last=messages.value.at(-1)
      if(last?.role==='assistant'){if(last.content)last.stopped=true;else messages.value.pop()}
      return ''
    }
    if(messages.value.at(-1)?.role === "assistant") messages.value.pop()
    messages.value.pop()
    text.value = content
    error.value = e instanceof Error ? e.message : "Chưa gửi được câu hỏi."
    return ""
  } finally {
    if(live()){busy.value = false;aborter=null;void status.refetch();void threads.refetch();void scroll()}
  }
}
function newChat(nextMode = mode.value) {
  if (busy.value) return
  turn++
  loadingHistory.value=false
  voice.stop()
  current.value = ""
  messages.value = []
  text.value = ""
  error.value = ""
  mode.value = nextMode
  if(compact.value)showHistory.value = false
  voiceMode.value=false;showPreferences.value=false;composerMenu.value=false;following.value=true
}
async function openThread(thread: Thread) {
  if (busy.value) return
  const owner=ownerKey.value
  const requestTurn=++turn
  voice.stop()
  loadingHistory.value = true
  error.value = ""
  try {
    const res = await api<{ data: Message[] }>(`/api/v1/tenant/ai/conversations/${thread.id}`)
    if(owner!==ownerKey.value||requestTurn!==turn)return
    current.value = thread.id
    messages.value = res.data
    mode.value = thread.mode
    campaign.value = ""
    if(compact.value)showHistory.value = false
    following.value=true
    void scroll()
  } catch (e) { if(owner===ownerKey.value&&requestTurn===turn)error.value = e instanceof Error ? e.message : "Không mở được lịch sử." }
  finally { if(owner===ownerKey.value&&requestTurn===turn)loadingHistory.value = false }
}
async function removeThread(thread: Thread) {
  if (busy.value || !window.confirm("Xóa cuộc trò chuyện này?")) return
  try {
    await api(`/api/v1/tenant/ai/conversations/${thread.id}`, { method: "DELETE" })
    if (current.value === thread.id) newChat()
    await threads.refetch()
  } catch (e) { error.value = e instanceof Error ? e.message : "Không xóa được cuộc trò chuyện." }
}
async function copy(message: Message, index: number) {
  try { await navigator.clipboard.writeText(message.content); copied.value = index; setTimeout(() => { copied.value = -1 }, 1600) }
  catch { error.value = "Chưa sao chép được. Bạn có thể chọn nội dung để sao chép." }
}
function halt() { voice.stop(); aborter?.abort() }
async function voiceStart(loop: boolean) {
  if(!ready.value)return
  editingRecognized.value=false;voice.review.value=false;error.value=""
  if(busy.value) { halt(); for(let i=0;busy.value&&i<30;i++)await new Promise(resolve=>setTimeout(resolve,50));if(busy.value)return }
  void voice.start(loop)
}
watch(ownerKey, () => { turn++;aborter?.abort();voice.stop();busy.value=false;loadingHistory.value=false;current.value = ""; messages.value = []; text.value = "";campaign.value="";emberContext.value="";threadSearch.value='' })
watch(() => props.active, active => { if (!active) { voice.stop(); aborter?.abort();voiceMode.value=false;showPreferences.value=false } })
onBeforeUnmount(() => { aborter?.abort();voiceMode.value=false })
defineExpose({ stop: () => {voice.stop(); aborter?.abort()} })
</script>

<template>
  <div ref="shell" class="ec-root" :class="{'ec-root--compact':compact,'ec-root--sidebar':showHistory,'ec-root--voice':voiceMode}" :data-ember-theme="theme" @keydown="localEscape" @pointerdown="!($event.target as HTMLElement).closest('.ec-plus-menu')&&(composerMenu=false)">
    <button v-if="compact&&showHistory" type="button" class="ec-scrim" aria-label="Đóng lịch sử trò chuyện" @click="showHistory=false" />
    <aside v-show="showHistory" class="ec-sidebar" aria-label="Không gian Ember" @keydown="compact&&trapPanel($event)">
      <div class="ec-sidebar-brand"><span><EmberAvatar /></span><div><b>Ember</b><small>Trợ lý của bạn</small></div><button v-if="compact" type="button" class="ec-icon" aria-label="Đóng lịch sử" @click="showHistory=false"><X :size="17" /></button></div>
      <button type="button" class="ec-nav-item ec-new" :disabled="busy" @click="newChat()"><Plus :size="17"/><span>Cuộc trò chuyện mới</span><kbd>＋</kbd></button>
      <label class="ec-search"><Search :size="15"/><input v-model="threadSearch" type="search" aria-label="Tìm cuộc trò chuyện" placeholder="Tìm cuộc trò chuyện…" /></label>
      <div class="ec-sidebar-scroll">
        <div class="ec-group-title">Không gian làm việc</div>
        <button v-for="item in modes" :key="item.key" type="button" class="ec-nav-item" :class="{'is-current':mode===item.key&&!current}" :disabled="busy" @click="newChat(item.key)"><component :is="item.icon" :size="16"/><span>{{item.label}}</span><ChevronRight v-if="mode===item.key&&!current" :size="13"/></button>
        <div class="ec-group-title ec-group-title--history"><span>Trò chuyện gần đây</span><span>{{filteredThreads.length}}</span></div>
        <p v-if="threads.isLoading.value" class="ec-sidebar-empty">Đang tải lịch sử…</p>
        <div v-else-if="threads.isError.value" class="ec-sidebar-empty">Chưa tải được lịch sử. <button type="button" @click="threads.refetch()">Thử lại</button></div>
        <p v-else-if="!filteredThreads.length" class="ec-sidebar-empty">{{threadSearch?'Không tìm thấy cuộc trò chuyện.':'Cuộc trò chuyện của bạn sẽ xuất hiện ở đây.'}}</p>
        <div v-for="thread in filteredThreads" :key="thread.id" class="ec-thread" :class="{'is-current':current===thread.id}"><button type="button" :disabled="busy||loadingHistory" @click="openThread(thread)"><MessageSquareText :size="15"/><span>{{thread.title}}</span></button><button type="button" class="ec-thread-delete" :disabled="busy" :aria-label="`Xóa ${thread.title}`" @click="removeThread(thread)"><Trash2 :size="13"/></button></div>
        <template v-if="camps.data.value?.data.length"><div class="ec-group-title">Chiến dịch của bạn</div><button v-for="item in camps.data.value.data.slice(0,5)" :key="item.id" type="button" class="ec-nav-item" :class="{'is-current':campaign===item.id}" :disabled="busy" @click="pickCampaign(item.id)"><FolderOpen :size="15"/><span>{{item.name}}</span></button></template>
      </div>
      <div class="ec-sidebar-footer"><span class="ec-user-initials">{{initials}}</span><div><b>{{userName}}</b><small>Không gian cá nhân</small></div><button type="button" class="ec-icon" aria-label="Tùy chọn Ember" @click="openPreferences"><Settings2 :size="17"/></button></div>
    </aside>

    <div class="ec-main">
      <header class="ec-header">
        <button type="button" class="ec-icon" aria-label="Lịch sử trò chuyện" :aria-expanded="showHistory" @click="showHistory=!showHistory"><PanelLeft :size="17"/></button>
        <div class="ec-title"><h1>{{currentTitle}}</h1><p>{{campaign?campaignName:selectedMode.sub}}</p></div>
        <span class="ec-connection" :class="{'is-ready':ready}"><i/>{{ready?'Đã kết nối':status.isLoading.value?'Đang kết nối':'Chưa kết nối'}}</span>
        <button type="button" class="ec-icon ec-theme" :aria-label="theme==='dark'?'Giao diện sáng Ember':'Giao diện tối Ember'" @click="toggleTheme"><Sun v-if="theme==='dark'" :size="17"/><Moon v-else :size="17"/></button>
        <button type="button" class="ec-icon ec-settings" aria-label="Tùy chọn Ember" @click="openPreferences"><Settings2 :size="17"/></button>
        <slot name="window-actions"/>
      </header>
      <div v-if="status.isError.value" class="ec-notice" role="alert">Chưa tải được trạng thái Ember. <button type="button" @click="status.refetch()">Thử lại</button></div>
      <div v-else-if="status.data.value&&!ready" class="ec-notice" role="status"><Bot :size="18"/><span>Ember đang chờ kết nối.<NuxtLink v-if="status.data.value.data.can_configure" to="/setting/ai"> Mở cài đặt kết nối</NuxtLink></span></div>

      <main class="ec-body">
        <section v-if="showPreferences" class="ec-preferences" role="dialog" aria-modal="true" aria-labelledby="ember-preferences-title" @keydown="trapPanel">
          <header><div><small>CÁ NHÂN HÓA</small><h2 id="ember-preferences-title">Tùy chọn Ember</h2></div><button type="button" class="ec-icon" aria-label="Đóng tùy chọn" @click="showPreferences=false"><X :size="18"/></button></header>
          <p class="ec-preferences-intro">Đặt ngữ cảnh làm việc và giọng nói phù hợp với bạn.</p>
          <div class="ec-preference-fields">
            <label><span>Chiến dịch đang làm việc</span><Select v-model="campaign" :options="campaignOptions" :disabled="busy" placeholder="Chọn chiến dịch"/></label>
            <label><span>Ember gọi bạn thế nào</span><Select v-model="addressMode" aria-label="Ember gọi bạn thế nào" :options="addressOptions" :disabled="busy||personaBusy" @update:model-value="savePersona"/></label>
            <div class="ec-voice-choice"><label><span>Giọng nói</span><Combobox v-model="natural.selected.value" :options="voiceOptions" :clearable="false" :disabled="busy" placeholder="Chọn giọng"/></label><button type="button" class="ec-icon" aria-label="Nghe Ember chào" @click="greet()"><Volume2 :size="18"/></button></div>
            <label class="ec-speed"><span>Tốc độ đọc <output>{{natural.speed.value.toFixed(2).replace(/0$/,'')}}×</output></span><input v-model.number="natural.speed.value" type="range" min="0.7" max="1.5" step="0.05" aria-label="Tốc độ giọng Ember" :disabled="busy"/><small>Chậm rãi <span>Nhanh hơn</span></small></label>
          </div>
          <div class="ec-preference-note"><Sparkles :size="17"/><p>Ember tự điều phối các mô hình AI. Giọng nói chỉ phát khi bạn chủ động bấm nghe hoặc trò chuyện thoại.</p></div>
          <a v-if="status.data.value?.data.can_configure&&status.data.value.data.management_url" :href="status.data.value.data.management_url" target="_blank" rel="noopener noreferrer" class="ec-studio-link" @click="openKnowledge"><Settings2 :size="16"/>Quản lý mô hình trên VPS<ExternalLink :size="14"/></a>
          <NuxtLink v-else-if="status.data.value?.data.can_configure" to="/setting/ai" class="ec-studio-link" @click="openKnowledge">Cài đặt kết nối Ember<ExternalLink :size="14"/></NuxtLink>
          <p v-if="error||natural.error.value" class="ec-error" role="alert">{{error||natural.error.value}}</p>
          <button type="button" class="ec-primary" @click="showPreferences=false">Xong</button>
        </section>

        <section v-if="voiceMode && !showPreferences" class="aid__voice-stage" aria-label="Trò chuyện thoại với Ember">
          <div class="aid__voice-top"><span>Trò chuyện cùng Ember</span><button type="button" @click="leaveVoice"><MessageSquareText :size="16" />Về chat</button></div>
          <div class="aid__voice-orb" :class="{talking:natural.playing.value,listening:voice.phase.value==='listening'}"><EmberAvatar /></div>
          <div class="aid__voice-wave" aria-hidden="true"><i v-for="n in 7" :key="n" :style="{height:(7+(voice.phase.value==='listening'?voice.level.value*35*Math.abs(Math.sin(n)):natural.playing.value?14:0))+'px',animationDelay:(n*.08)+'s'}" /></div>
          <p class="aid__voice-heading" role="status">{{ voiceLabel }}</p>
          <p v-if="voice.phase.value==='listening'" class="aid__voice-hint">Nói trọn câu đi, Ember đang nghe đây.</p>
          <p v-else class="aid__voice-hint">{{ voice.paused.value?'Chạm micro khi muốn nói tiếp.':'Có thể ngắt lời Ember bằng nút micro.' }}</p>
          <form v-if="editingRecognized" class="aid__voice-correction" @submit.prevent="submitCorrection"><label>Câu bạn muốn hỏi<textarea v-model="correction" rows="3" maxlength="5000" aria-label="Sửa câu Ember nghe được" /></label><button type="submit" :disabled="busy || !correction.trim()">Gửi câu đã sửa</button></form>
          <div v-else-if="voice.recognized.value" class="aid__heard"><span>Ember nghe được</span><p>{{ voice.recognized.value }}</p><button type="button" @click="editRecognized">Sửa lời</button></div>
          <p v-if="lastReply && !editingRecognized" class="aid__spoken-preview">{{ lastReply }}</p>
          <p v-if="error || voice.error.value || natural.error.value" class="aid__error" role="alert">{{ error || voice.error.value || natural.error.value }}</p>
          <div class="aid__voice-controls"><button type="button" class="aid__voice-secondary" :aria-label="voice.paused.value?'Tiếp tục nói chuyện':'Tạm dừng nói chuyện'" @click="togglePause"><Play v-if="voice.paused.value" :size="20"/><Pause v-else :size="20" /></button><button type="button" class="aid__voice-mic" :disabled="voice.phase.value==='transcribing' || editingRecognized" :aria-label="voice.phase.value==='listening'?'Gửi lời vừa nói':busy?'Ngắt lời Ember':'Bắt đầu nói'" @click="voiceStart(true)"><LoaderCircle v-if="voice.phase.value==='transcribing'" :size="26" class="aid__spin"/><Mic v-else :size="29" /></button><button type="button" class="aid__voice-secondary" aria-label="Kết thúc nói chuyện" @click="leaveVoice"><X :size="22" /></button></div>
        </section>

        <div v-show="!voiceMode&&!showPreferences" ref="feed" class="ec-feed" role="log" aria-label="Nội dung cuộc trò chuyện" :aria-busy="busy||loadingHistory" @scroll.passive="onFeedScroll">
          <div class="ec-feed-inner">
            <section v-if="!messages.length&&!loadingHistory" class="ec-welcome">
              <div class="ec-welcome-avatar"><EmberAvatar/></div><span class="ec-eyebrow">KHÔNG GIAN LÀM VIỆC CỦA BẠN</span><h2>Giao việc cho Ember.</h2><p>{{greeting}}</p>
              <div class="ec-starters"><button v-for="(starter,index) in starters" :key="starter" type="button" :disabled="!ready||busy" @click="send(starter)"><component :is="suggestionIcons[index%suggestionIcons.length]" :size="18"/><span>{{starter}}</span><ChevronRight :size="14"/></button></div>
              <span class="ec-welcome-scope"><ShieldCheck :size="13"/>Chỉ làm việc với dữ liệu bạn được phép truy cập</span>
            </section>
            <article v-for="(message,index) in messages" :key="index" class="ec-message" :class="`ec-message--${message.role}`">
              <div class="ec-message-avatar"><EmberAvatar v-if="message.role==='assistant'"/><UserRound v-else :size="16"/></div>
              <div class="ec-message-content"><header><b>{{message.role==='assistant'?'Ember':userName}}</b><time v-if="message.created_at">{{timeLabel(message.created_at)}}</time><span v-if="message.stopped" class="ec-stopped">Đã dừng</span><span v-if="busy&&index===messages.length-1&&message.content" class="ec-live">Đang viết</span></header>
                <EmberMessage v-if="message.content" :content="message.content"/>
                <details v-if="message.sources?.length" class="ec-results"><summary><span><Check :size="14"/>Nguồn & kết quả</span><span>{{message.sources.length}}<ChevronDown :size="13"/></span></summary><div class="ec-source-list"><template v-for="source in message.sources" :key="source.url">
                  <a v-if="source.kind==='web'&&webURL(source.url)" :href="webURL(source.url)" target="_blank" rel="noopener noreferrer"><Globe :size="16"/><span><b>{{source.label}}</b><small>{{sourceHost(source.url)}}</small></span><ExternalLink :size="13"/></a>
                  <button v-else-if="source.kind&&source.kind!=='web'" type="button" :disabled="!!sourceBusy" @click="sourceAction(source)"><FileSpreadsheet v-if="source.kind==='download'" :size="16"/><Link2 v-else :size="16"/><span><b>{{sourceCopied===source.url?'Đã sao chép':sourceBusy===source.url?'Đang xử lý…':source.label}}</b><small>{{source.kind==='download'?'Báo cáo Excel · Theo quyền tài khoản':'Link chiến dịch · Bấm để sao chép'}}</small></span><Copy v-if="source.kind==='tracking_link'" :size="13"/><ArrowDown v-else :size="13"/></button>
                  <NuxtLink v-else-if="!source.kind" :to="source.url"><FolderOpen :size="16"/><span><b>{{source.label}}</b><small>Dữ liệu trong HUB</small></span><ChevronRight :size="13"/></NuxtLink>
                </template></div></details>
                <div v-if="message.content&&message.role==='assistant'" class="ec-message-actions"><button type="button" :disabled="voice.phase.value!=='idle'||busy" aria-label="Đọc câu trả lời" @click="voice.speak(message.content)"><Volume2 :size="14"/></button><button type="button" aria-label="Sao chép câu trả lời" @click="copy(message,index)"><Check v-if="copied===index" :size="14"/><Copy v-else :size="14"/></button></div>
                <div v-else-if="message.role==='user'" class="ec-message-actions"><button type="button" :disabled="busy" aria-label="Dùng lại câu hỏi" @click="useQuestion(message)"><Copy :size="13"/>Dùng lại câu hỏi</button></div>
              </div>
            </article>
            <div v-if="loadingHistory" class="ec-loading" role="status"><LoaderCircle :size="16" class="ec-spin"/>Đang mở cuộc trò chuyện…</div>
            <details v-if="busy" class="ec-activity" open><summary><span class="ec-thinking-dot"/><span>{{messages.at(-1)?.content?'Đang nhận câu trả lời':'Ember đang xử lý yêu cầu'}}</span><ChevronDown :size="13"/></summary><div><p><Check :size="13"/>Đã gửi yêu cầu theo quyền tài khoản của bạn</p><p><LoaderCircle :size="13" class="ec-spin"/>{{messages.at(-1)?.content?'Đang hiển thị phản hồi trực tiếp':'Đang chờ phản hồi từ Ember'}}</p></div></details>
            <div ref="bottom"/>
          </div>
        </div>
        <button v-if="!following&&messages.length&&!voiceMode&&!showPreferences" type="button" class="ec-jump" aria-label="Đến tin nhắn mới nhất" @click="jumpToLatest"><ArrowDown :size="16"/></button>
      </main>

      <footer v-show="!voiceMode&&!showPreferences" class="ec-composer-area">
        <p v-if="error||voice.error.value||natural.error.value" class="ec-error" role="alert">{{error||voice.error.value||natural.error.value}}</p>
        <div v-if="voice.phase.value!=='idle'||voice.continuous.value" class="ec-recording" role="status"><i/>{{voiceLabel}}<span v-if="voice.phase.value==='listening'">{{voice.elapsed.value}}s</span><button type="button" @click="halt()"><Square :size="12"/>Dừng</button></div>
        <form class="ec-composer" @submit.prevent="send()">
          <textarea ref="input" v-model="text" rows="1" maxlength="5000" aria-label="Câu hỏi cho trợ lý Ember" placeholder="Giao việc cho Ember…" :disabled="busy||!ready||voice.phase.value!=='idle'" @keydown="composerKey"/>
          <div class="ec-composebar">
            <div class="ec-plus-menu"><button type="button" class="ec-icon" aria-label="Thêm tùy chọn trò chuyện" :aria-expanded="composerMenu" @click="composerMenu=!composerMenu"><Plus :size="18"/></button><div v-if="composerMenu" class="ec-menu" role="group" aria-label="Tùy chọn trò chuyện"><button type="button" @click="composerMenu=false;openPreferences()"><FolderOpen :size="15"/>Chiến dịch & giọng nói</button><button type="button" :disabled="busy" @click="newChat()"><Plus :size="15"/>Cuộc trò chuyện mới</button><button type="button" @click="composerMenu=false;showHistory=true"><History :size="15"/>Lịch sử trò chuyện</button></div></div>
            <label class="ec-mode-select"><component :is="selectedMode.icon" :size="14"/><select :value="mode" aria-label="Chế độ trợ lý" :disabled="busy" @change="newChat(($event.target as HTMLSelectElement).value)"><option v-for="item in modes" :key="item.key" :value="item.key">{{item.label}}</option></select><ChevronDown :size="12"/></label>
            <span class="ec-auto" title="Ember tự điều phối mô hình AI"><Sparkles :size="12"/>Tự động</span>
            <div class="ec-compose-end"><button type="button" class="ec-icon ec-talk" aria-label="Trò chuyện thoại" :disabled="!ready||busy||!voice.supported.value" @click="enterVoice()"><AudioLines :size="18"/></button><button type="button" class="ec-icon ec-dictate" :disabled="!ready||busy||!voice.supported.value" :aria-label="voice.phase.value==='listening'?'Gửi bản ghi':'Nói bằng micro'" @click="voiceStart(false)"><Mic :size="17"/></button><button v-if="busy" type="button" class="ec-send ec-send--stop" aria-label="Dừng trả lời" @click="halt()"><Square :size="14" fill="currentColor"/></button><button v-else type="submit" class="ec-send" :disabled="!ready||!text.trim()||voice.phase.value!=='idle'" aria-label="Gửi câu hỏi"><ArrowUp :size="18"/></button></div>
          </div>
        </form>
        <div class="ec-composer-caption"><span>Ember · Không giới hạn lượt</span><button type="button" aria-label="Ngữ cảnh chiến dịch" @click="openPreferences"><FolderOpen :size="11"/>{{campaignName}}</button></div>
      </footer>
    </div>
  </div>
</template>

