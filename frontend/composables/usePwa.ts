// The installed web app (owner, 2026-10-08: "bắt người dùng phải cài webapp thì mới được dùng. bấm vào cài đặt là
// m tự cài"). Chrome / Edge / Samsung on Android hand us an install prompt (beforeinstallprompt) that we keep and
// fire from our own button — the phone then asks once "Cài đặt?" and installs. iPhone has no such API: Safari only
// installs through Chia sẻ → Thêm vào MH chính, so there the gate shows those steps.
type InstallPrompt = Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: "accepted" | "dismissed" }> }

const state = reactive({ prompt: null as InstallPrompt | null, installed: false })

// --sat on <html>: how far the page runs under the status bar (env(safe-area-inset-top); 0 when the page starts
// below it, as the installed app does on iOS 26 — there iOS paints the status bar itself, from the fixed element at
// the top of the page, see StatusStrip.vue). Phone headers pad by it. html.pwa marks the installed app.
function measureTop() {
  const probe = document.createElement("div")
  probe.style.cssText = "position:fixed;top:0;left:0;width:1px;height:env(safe-area-inset-top,0px);visibility:hidden;pointer-events:none"
  document.body.appendChild(probe)
  const env = probe.getBoundingClientRect().height
  probe.remove()
  const standalone = (navigator as Navigator & { standalone?: boolean }).standalone === true || window.matchMedia("(display-mode: standalone)").matches
  const root = document.documentElement
  root.style.setProperty("--sat", `${Math.round(env)}px`)
  root.classList.toggle("pwa", standalone)
}

// Phones: no pinch zoom, no double-tap zoom, no rubber-band bounce or sideways drift of the whole page. iOS ignores
// user-scalable=no in the viewport tag, so pinch gestures are stopped here too. Scrolling inside lists, tables and
// the banner strip is untouched (one finger).
function lockZoom() {
  const stop = (e: Event) => e.preventDefault()
  document.addEventListener("gesturestart", stop, { passive: false })
  document.addEventListener("gesturechange", stop, { passive: false })
  document.addEventListener("gestureend", stop, { passive: false })
  document.addEventListener("touchmove", (e) => {
    if ((e as TouchEvent).touches.length > 1) e.preventDefault()
  }, { passive: false })
  document.documentElement.classList.add("phone")
}

export function capturePwa() {
  measureTop()
  if (/iPhone|iPad|iPod|Android/i.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1)) lockZoom()
  window.addEventListener("orientationchange", () => setTimeout(measureTop, 300))
  window.addEventListener("beforeinstallprompt", (e) => {
    e.preventDefault()
    state.prompt = e as InstallPrompt
  })
  window.addEventListener("appinstalled", () => {
    state.installed = true
    state.prompt = null
  })
  if ("serviceWorker" in navigator) navigator.serviceWorker.register("/sw.js?v=6", { scope: "/" }).catch(() => {})
}

export function usePwa() {
  const ua = navigator.userAgent
  const ios = /iPhone|iPad|iPod/i.test(ua) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1)
  const android = /Android/i.test(ua)
  const inApp = /Zalo|FBAN|FBAV|FB_IAB|Instagram|Line\/|TikTok|musical_ly/i.test(ua)
  const iosSafari = ios && !inApp && !/CriOS|FxiOS|EdgiOS|OPiOS/i.test(ua)
  const standalone = () =>
    window.matchMedia("(display-mode: standalone)").matches ||
    window.matchMedia("(display-mode: fullscreen)").matches ||
    (navigator as Navigator & { standalone?: boolean }).standalone === true
  const phone = ios || android

  async function install(): Promise<"accepted" | "dismissed" | "unavailable"> {
    const p = state.prompt
    if (!p) return "unavailable"
    await p.prompt()
    const choice = await p.userChoice
    state.prompt = null
    if (choice.outcome === "accepted") state.installed = true
    return choice.outcome
  }
  // Android in-app browsers (Zalo, Facebook) cannot install: reopen this page in Chrome.
  function chromeIntent() {
    const { host, pathname, search } = window.location
    return `intent://${host}${pathname}${search}#Intent;scheme=https;package=com.android.chrome;S.browser_fallback_url=${encodeURIComponent(window.location.href)};end`
  }
  return { state, ios, android, inApp, iosSafari, phone, standalone, install, chromeIntent }
}
