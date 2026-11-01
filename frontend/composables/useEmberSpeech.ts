import { emberAudioSession } from "~/lib/emberAudio"
// One unlocked media player survives SPA navigation; at most two audio chunks are prefetched.
export function useEmberSpeech() {
  const selected = ref('hoaimy')
  const speed = ref(1)
  const error = ref('')
  const playing = ref(false)
  type Piece = { text: string; audio?: Promise<ArrayBuffer | null> }
  let generation = 0
  let context: AudioContext | null = null
  let player: HTMLAudioElement | null = null
  let mediaURL=""
  let finish: (() => void) | undefined
  let queue: Piece[] = []
  let pendingText = ''
  let worker: Promise<void> | null = null
  const controllers = new Set<AbortController>()

  function unlock() {
    try {
      emberAudioSession("media");context??=new AudioContext();void context.resume().catch(()=>{})
      if(!player){
        player=new Audio();player.preload="auto"
        const bytes=new ArrayBuffer(44+1600);const view=new DataView(bytes)
        const word=(at:number,value:string)=>{for(let i=0;i<value.length;i++)view.setUint8(at+i,value.charCodeAt(i))}
        word(0,"RIFF");view.setUint32(4,1636,true);word(8,"WAVE");word(12,"fmt ");view.setUint32(16,16,true);view.setUint16(20,1,true);view.setUint16(22,1,true);view.setUint32(24,8000,true);view.setUint32(28,16000,true);view.setUint16(32,2,true);view.setUint16(34,16,true);word(36,"data");view.setUint32(40,1600,true)
        const silent=URL.createObjectURL(new Blob([bytes],{type:"audio/wav"}));player.src=silent;void player.play().catch(()=>{});setTimeout(()=>URL.revokeObjectURL(silent),2000)
      }
    }
    catch { error.value = 'Trình duyệt chưa phát được âm thanh.' }
  }
  function stop() {
    generation++
    controllers.forEach(c => c.abort()); controllers.clear()
    player?.pause()
    if(player){player.onended=null;player.onerror=null;player.removeAttribute("src");player.load()}
    if(mediaURL){URL.revokeObjectURL(mediaURL);mediaURL=""}
    finish?.(); finish = undefined
    queue = []; pendingText = ''; worker = null; playing.value = false
  }
  async function play(buffer: ArrayBuffer, turn: number) {
    if(turn!==generation)return
    emberAudioSession("media")
    player??=new Audio()
    const element=player
    element.preload="auto"
    if(mediaURL)URL.revokeObjectURL(mediaURL)
    const header=new Uint8Array(buffer,0,Math.min(4,buffer.byteLength))
    const mime=header[0]===82&&header[1]===73&&header[2]===70&&header[3]===70?"audio/wav":"audio/mpeg"
    mediaURL=URL.createObjectURL(new Blob([buffer],{type:mime}))
    element.src=mediaURL
    await new Promise<void>((resolve,reject)=>{
      finish=resolve
      element.onended=()=>resolve()
      element.onerror=()=>reject(new Error("Chưa phát được giọng Ember."))
      void element.play().then(()=>{if(turn===generation)playing.value=true}).catch(reject)
    })
    if(turn===generation){finish=undefined;playing.value=false}
  }
  async function fetchAudio(text: string, turn: number) {
    if(turn!==generation)return null
    const controller=new AbortController();controllers.add(controller)
    try {
      const response=await fetch('/api/v1/tenant/ai/speech',{method:'POST',credentials:'include',headers:{'Content-Type':'application/json'},body:JSON.stringify({text,voice:selected.value,speed:speed.value}),signal:controller.signal})
      if(!response.ok)throw new Error('Giọng đang bận rồi. Đợi chút gọi Ember lại nhé.')
      if(response.headers.get('X-Ember-Voice-Fallback')==='1')error.value='Giọng trực tuyến đang bận; Ember đang dùng giọng dự phòng.'
      return await response.arrayBuffer()
    } catch(e) {
      if(turn===generation)error.value=e instanceof Error?e.message:'Chưa phát được giọng Ember.'
      return null
    } finally {controllers.delete(controller)}
  }
  function prefetch(turn: number) {
    for(const piece of queue.slice(0,2))piece.audio??=fetchAudio(piece.text,turn)
  }
  function enqueue(text: string) {
    if(!text.trim())return
    queue.push({text});const turn=generation;prefetch(turn)
    if(worker)return
    worker=(async()=>{
      try {
        while(turn===generation && queue.length){
          const piece=queue[0]!;prefetch(turn)
          const audio=await piece.audio
          if(turn!==generation)return
          if(audio)await play(audio,turn)
          if(turn!==generation)return
          queue.shift();prefetch(turn)
        }
      } catch {if(turn===generation)error.value='Chưa phát được giọng Ember. Bấm loa để thử lại nhé.'}
      finally {if(turn===generation){worker=null;playing.value=false}}
    })()
  }
  function begin(){stop();unlock();error.value=''}
  async function prepareCapture(){stop();if(context?.state === "running")await context.suspend().catch(()=>{});emberAudioSession("capture")}
  function feed(text:string){
    pendingText+=text
    let match:RegExpMatchArray|null
    while((match=pendingText.match(/^([\s\S]{45,}?[.!?。](?:\s|$)|[\s\S]{60,}?\n)/))){enqueue(match[0]);pendingText=pendingText.slice(match[0].length)}
    while(pendingText.length>600){let end=pendingText.lastIndexOf(' ',600);if(end<1)end=600;enqueue(pendingText.slice(0,end));pendingText=pendingText.slice(end)}
  }
  async function drain(){if(pendingText.trim())enqueue(pendingText);pendingText='';await worker}
  async function speak(text:string){begin();feed(text.replace(/[*#`]/g,''));await drain()}
  async function greet(text='Ember đây. Giao việc đi, rồi làm cho tới nơi nhé!'){
    begin();const turn=generation;const controller=new AbortController();controllers.add(controller)
    try{
      const response=await fetch('/api/v1/tenant/ai/speech',{method:'POST',credentials:'include',headers:{'Content-Type':'application/json'},body:JSON.stringify({text,voice:selected.value,speed:speed.value}),signal:controller.signal})
      if(!response.ok)throw new Error()
      await play(await response.arrayBuffer(),turn)
    }catch{if(turn===generation)error.value='Bấm loa gọi Ember lại nhé.'}
    finally{controllers.delete(controller)}
  }

  onMounted(()=>{
    const saved=localStorage.getItem('ember-voice-v2');if(saved && /^[a-z][a-z0-9-]{0,30}$/.test(saved))selected.value=saved
    const rate=Number(localStorage.getItem('ember-speed'));if(rate>=.7&&rate<=1.5)speed.value=rate
  })
  watch(selected,value=>{stop();localStorage.setItem('ember-voice-v2',value)})
  watch(speed,value=>{stop();localStorage.setItem('ember-speed',String(value))})
  onBeforeUnmount(()=>{stop();player=null;void context?.close().catch(()=>{})})
  return {selected,speed,error,playing,stop,speak,greet,unlock,begin,feed,drain,prepareCapture}
}
