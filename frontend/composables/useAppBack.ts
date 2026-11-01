// In-app back stack for the installed iPhone app (owner, 2026-10-08: "vuốt trái phải lui lại tiến tới là thế đéo
// nào"). iOS lets a swipe from the screen edge go back / forward through the web history; an app must not do that.
// So in the installed app on iPhone every navigation replaces the current history entry (there is never anything to
// swipe to) and the app keeps its own list of pages for the "Quay lại" button. Android keeps normal history: its
// system Back button is how people go back there.
const stack: string[] = []
let replacing = false

export function appHistoryMode() {
  if (typeof window === "undefined") return false
  const ios = /iPhone|iPad|iPod/i.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1)
  const standalone = (navigator as Navigator & { standalone?: boolean }).standalone === true || window.matchMedia("(display-mode: standalone)").matches
  return ios && standalone
}

export function rememberPage(from: string) {
  if (replacing) {
    replacing = false
    return
  }
  if (from && stack[stack.length - 1] !== from) stack.push(from)
  if (stack.length > 50) stack.shift()
}

/** Go back one page inside the app; false when there is nothing to go back to. */
export function appBack(): boolean {
  const prev = stack.pop()
  if (!prev) return false
  replacing = true
  navigateTo(prev, { replace: true })
  return true
}

/** "Quay lại" anywhere: the app's own stack on the installed iPhone app, browser history elsewhere, else fallback. */
export function goBack(fallback = "/menu") {
  if (appHistoryMode()) {
    if (!appBack()) navigateTo(fallback, { replace: true })
    return
  }
  if (window.history.length > 1) window.history.back()
  else navigateTo(fallback)
}
