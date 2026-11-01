import { emberAudioSession } from "~/lib/emberAudio"

// Voice processing stays on the device except for the short recording sent to Whisper. The server never saves
// recordings. Stop releases every microphone track and cancels speech; a response from an old turn cannot restart it.
export function useAssistantVoice(onTranscript: (text: string) => Promise<string>, natural?: ReturnType<typeof useEmberSpeech>, context?: () => {campaign_id?:string}) {
  const phase = ref<"idle" | "listening" | "transcribing" | "thinking" | "speaking">("idle")
  const error = ref("")
  const continuous = ref(false)
  const supported = ref(false)
  const elapsed = ref(0)
  const recognized = ref("")
  const review = ref(false)
  const level = ref(0)
  const paused = ref(false)
  let transcription: AbortController | null = null
  let stream: MediaStream | null = null
  let recorder: MediaRecorder | null = null
  let audio: AudioContext | null = null
  let timer: ReturnType<typeof setInterval> | undefined
  let next: ReturnType<typeof setTimeout> | undefined
  let generation = 0
  let speechDone: (() => void) | undefined

  async function release() {
    if(timer)clearInterval(timer)
    timer=undefined
    stream?.getTracks().forEach(track=>track.stop());stream=null
    const capture=audio;audio=null
    if(capture)await capture.close().catch(()=>{})
    level.value=0
    if(!stream)emberAudioSession("media")
  }
  function silence() {
    natural?.stop()
    if (import.meta.client) window.speechSynthesis?.cancel()
    speechDone?.()
    speechDone = undefined
  }
  function stop() {
    generation++
    continuous.value = false
    paused.value = false
    transcription?.abort();transcription=null
    if (next) clearTimeout(next)
    next = undefined
    if (recorder?.state === "recording") recorder.stop()
    recorder = null
    void release()
    silence()
    phase.value = "idle"
  }

  async function speak(text: string) {
    if (natural) { phase.value = "speaking"; await natural.speak(text); if(phase.value === "speaking") phase.value = "idle"; return }
    if (!import.meta.client || !("speechSynthesis" in window)) {
      error.value = "Thiết bị chưa hỗ trợ đọc câu trả lời. Bạn vẫn có thể xem nội dung chat."
      return
    }
    silence()
    phase.value = "speaking"
    const utterance = new SpeechSynthesisUtterance(text.replace(/[*#`]/g, "").slice(0, 6000))
    utterance.lang = "vi-VN"
    utterance.rate = 1.02
    const voice = window.speechSynthesis.getVoices().find(v => v.lang.toLowerCase().startsWith("vi"))
    if (voice) utterance.voice = voice
    await new Promise<void>(resolve => {
      speechDone = resolve
      utterance.onend = () => { speechDone = undefined; resolve() }
      utterance.onerror = event => {
        if (!["canceled", "interrupted"].includes(event.error)) error.value = "Không phát được giọng đọc trên thiết bị này. Bạn có thể đọc câu trả lời bên dưới."
        speechDone = undefined
        resolve()
      }
      window.speechSynthesis.speak(utterance)
    })
    if (phase.value === "speaking") phase.value = "idle"
  }

  async function start(loop = false) {
    if (!supported.value) { error.value = "Trình duyệt chưa hỗ trợ ghi âm. Hãy mở bằng Chrome hoặc Safari mới."; return }
    if (phase.value === "transcribing" || phase.value === "thinking") return
    if (phase.value === "listening") { recorder?.stop(); return }
    natural?.unlock()
    const current = ++generation
    review.value=false
    silence()
    await natural?.prepareCapture()
    if(current!==generation)return
    emberAudioSession("capture")
    continuous.value = loop
    paused.value = false
    error.value = ""
    try {
      const opened = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: true, autoGainControl: true, channelCount: 1 }, video: false })
      if (current !== generation) { opened.getTracks().forEach(track=>track.stop()); return }
      stream=opened
      emberAudioSession("recording")
      const mime = ["audio/webm;codecs=opus", "audio/mp4", "audio/ogg;codecs=opus"].find(t => MediaRecorder.isTypeSupported(t))
      const rec = new MediaRecorder(stream, mime ? { mimeType: mime } : undefined)
      recorder = rec
      const chunks: Blob[] = []
      let size = 0
      let voiced = false
      let voiceFrames = 0
      let noise = .004
      let quietAt = 0
      const begun = Date.now()
      let analyser: AnalyserNode | undefined
      let samples: Uint8Array<ArrayBuffer> | undefined
      try {
        audio = new AudioContext()
        await audio.resume()
        analyser = audio.createAnalyser()
        analyser.fftSize = 1024
        audio.createMediaStreamSource(stream).connect(analyser)
        samples = new Uint8Array(analyser.fftSize)
      } catch { /* the record button and 45-second cap still work without silence detection */ }
      rec.ondataavailable = e => { if (e.data.size) { chunks.push(e.data); size += e.data.size; if (size > 4_500_000 && rec.state === "recording") rec.stop() } }
      rec.onerror = () => { error.value = "Ghi âm bị gián đoạn. Hãy thử lại."; stop() }
      rec.onstop = async () => {
        if(current!==generation){chunks.length=0;return}
        await release()
        recorder = null
        if (current !== generation) return
        if (!size) { phase.value = "idle"; error.value = "Chưa nhận được giọng nói."; continuous.value = false; return }
        phase.value = "transcribing"
        try {
          const form = new FormData()
          form.append("audio", new Blob(chunks, { type: rec.mimeType }), "voice")
          const selected=context?.();if(selected?.campaign_id)form.append("campaign_id",selected.campaign_id)
          transcription = new AbortController()
          const response=await fetch("/api/v1/tenant/ai/transcribe",{method:"POST",credentials:"include",body:form,signal:transcription.signal})
          const res=await response.json()
          if(!response.ok)throw new Error(res.error?.message||"Ember chưa nghe rõ. Nói lại một câu nào.")
          chunks.length = 0
          if (current !== generation) return
          const text = res.data.text.trim()
          if (!text) { error.value = "Chưa nghe rõ. Bạn thử nói lại nhé."; continuous.value = false; phase.value = "idle"; return }
          recognized.value = text
          if(res.data.uncertain){review.value=true;paused.value=true;phase.value="idle";error.value="Khoan, Ember nghe chưa chắc. Sửa câu bên dưới rồi gửi nhé.";return}
          review.value=false
          phase.value = "thinking"
          const answer = await onTranscript(text)
          if (current !== generation) return
          if (answer && !natural) await speak(answer)
          if (current !== generation) return
          phase.value = "idle"
          if (continuous.value && !paused.value && answer) next = setTimeout(() => { void start(true) }, 350)
          else continuous.value = false
        } catch (e) {
          if (current !== generation) return
          error.value = e instanceof Error ? e.message : "Chưa xử lý được giọng nói."
          continuous.value = false
          phase.value = "idle"
        }
      }
      phase.value = "listening"
      elapsed.value = 0
      rec.start(250)
      timer = setInterval(() => {
        elapsed.value = Math.floor((Date.now() - begun) / 1000)
        if (analyser && samples) {
          analyser.getByteTimeDomainData(samples)
          const rms = Math.sqrt(samples.reduce((sum, n) => sum + ((n - 128) / 128) ** 2, 0) / samples.length)
          level.value=Math.min(1,rms*12)
          if(!voiced&&Date.now()-begun<500)noise=Math.min(.025,noise*.8+rms*.2)
          if(rms>Math.max(.009,noise*2.3)){voiceFrames++;if(voiceFrames>=2)voiced=true;quietAt=0}
          else {voiceFrames=0;if(voiced&&!quietAt)quietAt=Date.now()}
        }
        if (elapsed.value >= 60 || (voiced && quietAt && Date.now() - quietAt > 1600)) {
          if (rec.state === "recording") rec.stop()
        }
      }, 150)
    } catch (e) {
      await release()
      phase.value = "idle"
      continuous.value = false
      const name = e instanceof DOMException ? e.name : ""
      error.value = name === "NotAllowedError" ? "Bạn cần cho phép dùng micro trong cài đặt trình duyệt." : "Không mở được micro. Kiểm tra thiết bị rồi thử lại."
    }
  }

  function pause() {
    const keep=continuous.value;stop();continuous.value=keep;paused.value=true
  }
  async function resume(){paused.value=false;await start(true)}
  onMounted(() => { supported.value = typeof navigator.mediaDevices?.getUserMedia === "function" && typeof window.MediaRecorder === "function" })
  onBeforeUnmount(stop)
  return { phase, continuous, supported, elapsed, recognized, review, level, paused, error, start, stop, pause, resume, speak, silence }
}
