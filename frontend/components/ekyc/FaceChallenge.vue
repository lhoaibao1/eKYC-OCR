<script setup lang="ts">
import { LoaderCircle, RotateCcw, ScanFace } from "lucide-vue-next"
import { actionLabel, type Action, type Challenge } from "~/lib/ekyc"

// The face check, against spoofing:
// - the actions and their order come from the server on the spot (random each time, used once, 3 minutes);
// - each action must be seen by the face-landmark model (head turned / tilted relative to the person's own
//   neutral pose, eyes closed then open, smile, open mouth) within 8 seconds, then a photo is taken;
// - the face must stay in view the whole time, alone; losing it, or running out of time, starts over with a new
//   challenge;
// - virtual cameras (OBS, ManyCam…) are refused;
// - it ends with a straight-on portrait. The server also checks the timing.
// Only three photos are kept: turned left, turned right (taken during those steps) and straight on.
// Smoothness: the camera runs at 640×480, the model looks at most ~15 times a second, and the screen only
// updates when something it shows has changed.
export type FaceResult = { challengeId: string; portrait: Blob; steps: (Blob | null)[]; timings: number[] }
const props = defineProps<{ fetchChallenge: () => Promise<Challenge> }>()
const emit = defineEmits<{ done: [result: FaceResult] }>()

type Phase = "idle" | "loading" | "calibrate" | "act" | "final" | "done" | "error"
const phase = ref<Phase>("idle")
const say = ref("")
const error = ref("")
const progress = ref(0) // 0..1 for the ring
const index = ref(0)
const challenge = ref<Challenge | null>(null)
const video = ref<HTMLVideoElement | null>(null)
type Point = { x: number; y: number; z: number }
type Result = { faceLandmarks: Point[][]; faceBlendshapes?: { categories: { categoryName: string; score: number }[] }[] }
let stream: MediaStream | null = null
let model: { detectForVideo: (v: HTMLVideoElement, t: number) => Result; close: () => void } | null = null
let raf = 0
let startedAt = 0
let stepStarted = 0
let held = 0
let lostSince = 0
let base = { yaw: 0.5, pitch: 0.5 }
let calib: { yaw: number; pitch: number }[] = []
let blinkArmed = false
const photos: (Blob | null)[] = []
let pendingShots = 0
let lastRun = 0
let lastPaint = 0
const setSay = (v: string) => { if (say.value !== v) say.value = v }
const timings: number[] = []

const VIRTUAL = /virtual|obs|manycam|snap camera|xsplit|droidcam|epoccam|iriun|camo|splitcam|youcam|mmhmm|e2esoft|vcam/i

async function start() {
  error.value = ""
  phase.value = "loading"
  setSay("Đang mở camera…")
  try {
    stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: "user", width: { ideal: 640 }, height: { ideal: 480 }, frameRate: { ideal: 30, max: 30 } }, audio: false })
    const label = stream.getVideoTracks()[0]?.label ?? ""
    if (VIRTUAL.test(label)) throw Object.assign(new Error("virtual"), { name: "VirtualCamera" })
    setSay("Đang tải bộ nhận diện khuôn mặt…")
    if (!model) {
      const { FaceLandmarker, FilesetResolver } = await import("@mediapipe/tasks-vision")
      const files = await FilesetResolver.forVisionTasks("/mediapipe/wasm")
      const options = (delegate: "GPU" | "CPU") => ({
        baseOptions: { modelAssetPath: "/mediapipe/face_landmarker.task", delegate },
        runningMode: "VIDEO" as const,
        numFaces: 2,
        minFaceDetectionConfidence: 0.6,
        minFacePresenceConfidence: 0.6,
        outputFaceBlendshapes: true,
      })
      // The GPU is much faster; phones without WebGL support fall back to the CPU.
      model = (await FaceLandmarker.createFromOptions(files, options("GPU")).catch(() => FaceLandmarker.createFromOptions(files, options("CPU")))) as unknown as typeof model
    }
    challenge.value = await props.fetchChallenge()
    phase.value = "calibrate"
    await nextTick()
    video.value!.srcObject = stream
    await video.value!.play()
    reset()
    raf = requestAnimationFrame(tick)
  } catch (err) {
    stop()
    phase.value = "error"
    const name = (err as { name?: string })?.name
    error.value =
      name === "VirtualCamera" ? "Phát hiện camera ảo. Hãy dùng camera thật của điện thoại hoặc máy tính."
      : name === "NotAllowedError" ? "Bạn chưa cho phép dùng camera. Cho phép Camera trong cài đặt trình duyệt rồi thử lại."
      : name === "NotFoundError" ? "Không tìm thấy camera. Hãy làm bước này trên điện thoại."
      : (err as Error)?.message && (err as { status?: number }).status ? (err as Error).message
      : "Không bật được camera hoặc bộ nhận diện khuôn mặt. Thử lại."
  }
}

function reset() {
  index.value = 0
  held = 0
  lostSince = 0
  crowdSeen = 0
  calib = []
  blinkArmed = false
  photos.length = 0
  pendingShots = 0
  timings.length = 0
  progress.value = 0
  phase.value = "calibrate"
  setSay("Nhìn thẳng vào camera, giữ yên")
}

// Head pose from the landmarks: yaw 0.5 facing the camera, up toward the person's left; pitch smaller looking up.
function pose(f: Point[]) {
  const nose = f[1]!, l = f[234]!, r = f[454]!, top = f[10]!, chin = f[152]!
  return { yaw: (nose.x - l.x) / Math.max(1e-6, r.x - l.x), pitch: (nose.y - top.y) / Math.max(1e-6, chin.y - top.y), width: Math.abs(r.x - l.x), cx: (l.x + r.x) / 2 }
}
const shape = (res: Result, name: string) => res.faceBlendshapes?.[0]?.categories.find((c) => c.categoryName === name)?.score ?? 0

function seen(action: Action, res: Result, p: ReturnType<typeof pose>) {
  const dy = p.yaw - base.yaw, dp = p.pitch - base.pitch
  switch (action) {
    case "left": return dy > 0.16
    case "right": return dy < -0.16
    case "up": return dp < -0.07
    case "down": return dp > 0.07
    case "smile": return (shape(res, "mouthSmileLeft") + shape(res, "mouthSmileRight")) / 2 > 0.6
    case "mouth": return shape(res, "jawOpen") > 0.45
    case "blink": {
      const closed = (shape(res, "eyeBlinkLeft") + shape(res, "eyeBlinkRight")) / 2
      if (closed < 0.25) blinkArmed = true // eyes seen open first, so a photo with closed eyes does not pass
      return blinkArmed && closed > 0.55
    }
  }
}

// The person's face and whether a real second one is there (owner, 2026-11-19: one person alone in the frame was told
// "Chỉ để một khuôn mặt trong khung"). The detector sometimes finds a small or brief second "face" (a hand, a blurred
// object behind): only a face at least 40 % as wide as the largest — and 12 % of the frame — counts, and only when it
// stays for 8 frames (~½ s). A real second person or a photo held up is still refused. The largest face is the one
// followed, with its own blendshapes.
let crowdSeen = 0
function mainFace(res: Result): Result {
  if (!res.faceLandmarks.length) return res
  const widths = res.faceLandmarks.map((f) => pose(f).width)
  let main = 0
  widths.forEach((w, i) => { if (w > widths[main]!) main = i })
  const others = widths.filter((w, i) => i !== main && w >= Math.max(0.12, widths[main]! * 0.4)).length
  crowdSeen = others ? crowdSeen + 1 : 0
  if (others && crowdSeen >= 8) return res
  return { faceLandmarks: [res.faceLandmarks[main]!], faceBlendshapes: res.faceBlendshapes ? [res.faceBlendshapes[main]!] : undefined }
}

function fail(message: string) {
  stop()
  phase.value = "error"
  error.value = message
}

function tick() {
  const v = video.value
  if (!v || !model || !["calibrate", "act", "final"].includes(phase.value)) return
  const now = performance.now()
  if (now - lastRun < 66) {
    raf = requestAnimationFrame(tick)
    return
  }
  lastRun = now
  if (v.readyState >= 2) {
    const res = mainFace(model.detectForVideo(v, now))
    if (res.faceLandmarks.length !== 1) {
      held = 0
      setSay(res.faceLandmarks.length ? "Chỉ để một khuôn mặt trong khung" : "Đưa khuôn mặt vào khung")
      lostSince ||= now
      if (phase.value !== "calibrate" && now - lostSince > 1200) return fail("Mất khuôn mặt giữa chừng. Làm lại với thử thách mới.")
    } else {
      lostSince = 0
      const p = pose(res.faceLandmarks[0]!)
      if (p.width < 0.25) {
        held = 0
        setSay("Đưa mặt lại gần hơn")
      } else if (Math.abs(p.cx - 0.5) > 0.2 && phase.value === "calibrate") {
        setSay("Đưa mặt vào giữa khung")
      } else if (phase.value === "calibrate") {
        setSay("Nhìn thẳng vào camera, giữ yên")
        calib.push({ yaw: p.yaw, pitch: p.pitch })
        paint(calib.length / 25)
        if (calib.length >= 25) {
          base = { yaw: avg(calib.map((c) => c.yaw)), pitch: avg(calib.map((c) => c.pitch)) }
          phase.value = "act"
          startedAt = stepStarted = now
          progress.value = 0
        }
      } else if (phase.value === "act") {
        const action = challenge.value!.steps[index.value]!
        setSay(actionLabel[action])
        paint((now - stepStarted) / 8000)
        if (now - stepStarted > 8000) return fail("Hết thời gian cho một bước. Làm lại với thử thách mới.")
        if (seen(action, res, p)) {
          if (++held >= 3) {
            const at = index.value
            if (action === "left" || action === "right") { // only the turns are photographed
              pendingShots++
              snap((b) => {
                photos[at] = b
                pendingShots--
              })
            } else photos[at] = null
            timings.push(Math.round(now - startedAt))
            held = 0
            blinkArmed = false
            if (index.value < challenge.value!.steps.length - 1) {
              index.value++
              stepStarted = now
            } else {
              phase.value = "final"
              stepStarted = now
            }
          }
        } else held = 0
      } else if (phase.value === "final") {
        setSay("Nhìn thẳng vào camera")
        paint((now - stepStarted) / 8000)
        if (now - stepStarted > 8000) return fail("Hết thời gian. Làm lại với thử thách mới.")
        if (Math.abs(p.yaw - base.yaw) < 0.06 && Math.abs(p.pitch - base.pitch) < 0.04 && shape(res, "jawOpen") < 0.2) {
          if (++held >= 6) {
            phase.value = "done"
            snap((portrait) => {
              stop()
              const wait = () => (pendingShots === 0 ? emit("done", { challengeId: challenge.value!.id, portrait, steps: [...photos], timings: [...timings] }) : setTimeout(wait, 30))
              wait()
            })
            return
          }
        } else held = 0
      }
    }
  }
  raf = requestAnimationFrame(tick)
}

const avg = (xs: number[]) => xs.reduce((a, b) => a + b, 0) / xs.length
// The ring moves in steps of 5% at most ~10 times a second, instead of re-rendering on every frame.
function paint(v: number) {
  const next = Math.round(Math.min(1, v) * 20) / 20
  const now = performance.now()
  if (next !== progress.value && now - lastPaint > 90) {
    progress.value = next
    lastPaint = now
  }
}
function snap(done: (b: Blob) => void) {
  const v = video.value!
  const c = document.createElement("canvas")
  c.width = v.videoWidth
  c.height = v.videoHeight
  c.getContext("2d")!.drawImage(v, 0, 0)
  c.toBlob((b) => b && done(b), "image/jpeg", 0.9)
}
function stop() {
  cancelAnimationFrame(raf)
  stream?.getTracks().forEach((t) => t.stop())
  stream = null
}
onBeforeUnmount(() => {
  stop()
  model?.close()
  model = null
})
const ring = computed(() => `conic-gradient(${phase.value === "act" ? "#fbbf24" : "#22c55e"} ${progress.value * 360}deg, rgba(255,255,255,.18) 0)`)
</script>
<template>
  <div class="fc">
    <div v-if="phase === 'idle' || phase === 'error'" class="fc-intro">
      <div class="fc-badge"><ScanFace :size="40" /></div>
      <h2>Xác thực khuôn mặt</h2>
      <p>Hệ thống sẽ yêu cầu vài thao tác <b>ngẫu nhiên</b> (quay đầu, nháy mắt, cười…). Làm theo từng yêu cầu hiện trên màn hình, rồi nhìn thẳng để chụp chân dung.</p>
      <ul>
        <li>Đủ ánh sáng, không đeo kính râm, khẩu trang, mũ</li>
        <li>Chỉ một người trong khung hình</li>
        <li>Không dùng ảnh, video hay camera ảo</li>
      </ul>
      <p v-if="error" class="fc-error">{{ error }}</p>
      <button type="button" class="ek-btn" @click="start"><component :is="error ? RotateCcw : ScanFace" :size="18" /> {{ error ? "Làm lại" : "Bắt đầu" }}</button>
    </div>
    <p v-else-if="phase === 'loading'" class="fc-loading"><LoaderCircle :size="18" class="fc-spin" /> {{ say }}</p>
    <div v-if="['calibrate', 'act', 'final', 'done'].includes(phase)" class="fc-live">
      <div class="fc-ring" :style="{ background: ring }">
        <div class="fc-circle"><video ref="video" playsinline muted /></div>
      </div>
      <p class="fc-say">{{ phase === "done" ? "Xong!" : say }}</p>
      <ol v-if="challenge" class="fc-steps">
        <li v-for="(s, i) in challenge.steps" :key="i" :class="{ 'fc-now': phase === 'act' && i === index, 'fc-ok': i < index || phase === 'final' || phase === 'done' }" />
        <li :class="{ 'fc-now': phase === 'final', 'fc-ok': phase === 'done' }" />
      </ol>
    </div>
  </div>
</template>
<style scoped>
.fc { display: grid; gap: 16px; }
.fc-intro { display: grid; gap: 12px; justify-items: center; text-align: center; }
.fc-badge { display: grid; place-items: center; width: 84px; height: 84px; border-radius: 50%; background: rgba(255, 255, 255, .1); color: #93c5fd; }
.fc-intro h2 { margin: 0; font-size: 1.3rem; color: #fff; }
.fc-intro p { margin: 0; color: rgba(255, 255, 255, .78); font-size: .95rem; line-height: 1.5; }
.fc-intro ul { margin: 0; padding: 0; list-style: none; display: grid; gap: 6px; text-align: left; font-size: .9rem; color: rgba(255, 255, 255, .78); }
.fc-intro li { display: flex; gap: 10px; align-items: flex-start; line-height: 1.4; }
.fc-intro li::before { content: "•"; flex: none; color: #93c5fd; }
.fc-intro .ek-btn { width: 100%; }
.fc-error { color: #fca5a5 !important; font-weight: 600; }
.fc-loading { display: flex; align-items: center; justify-content: center; gap: 8px; margin: 40px 0; color: #fff; }
.fc-spin { animation: fc-spin 1s linear infinite; }
@keyframes fc-spin { to { transform: rotate(360deg); } }
.fc-live { display: grid; justify-items: center; gap: 16px; }
.fc-ring { display: grid; place-items: center; width: min(78vw, 320px); aspect-ratio: 1; border-radius: 50%; padding: 6px; contain: layout paint; }
.fc-circle { width: 100%; height: 100%; border-radius: 50%; overflow: hidden; background: #000; transform: translateZ(0); }
.fc-circle video { width: 100%; height: 100%; object-fit: cover; transform: scaleX(-1); }
.fc-say { margin: 0; min-height: 1.6em; font-size: 1.25rem; font-weight: 700; color: #fff; text-align: center; }
.fc-steps { display: flex; gap: 8px; margin: 0; padding: 0; list-style: none; }
.fc-steps li { width: 28px; height: 6px; border-radius: 3px; background: rgba(255, 255, 255, .2); }
.fc-steps .fc-now { background: #fbbf24; }
.fc-steps .fc-ok { background: #22c55e; }
</style>
