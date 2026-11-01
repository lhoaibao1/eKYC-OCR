// Bắt buộc cập nhật (owner, 2026-10-24: "khi user login vào buộc user phải update lên giao diện mới nhất"). The app
// asks the server which build it runs (/app-version); another build than this one means an update is out, and
// UpdateGate covers the app until the person takes it. What changed is the owner's own note for this kind of
// device (useReleases: "desktop" on a computer, "mobile" on a phone — owner, 2026-10-25).
const latestBuild = ref("")
const outdated = ref(false)

export function currentBuild() {
  return String(useRuntimeConfig().app.buildId)
}

export async function checkAppUpdate() {
  try {
    const res = await fetch(`/app-version?t=${Date.now()}`, { cache: "no-store", credentials: "same-origin" })
    if (!res.ok) return
    const next = (await res.json()) as { build?: string }
    if (!next.build) return
    latestBuild.value = next.build
    outdated.value = next.build !== currentBuild()
  } catch {
    /* offline: keep running */
  }
}

// Drop the kept app page and open the app again from the server (public/sw.js keeps the page; script files carry
// the build in their names, so they come fresh by themselves).
export async function applyAppUpdate() {
  const build = latestBuild.value
  try {
    if ("caches" in window) await (await caches.open("hub-shell-v1")).delete("/__shell")
    const reg = await navigator.serviceWorker?.getRegistration()
    await reg?.update()
  } catch {
    /* nothing kept */
  }
  const url = new URL(window.location.href)
  url.searchParams.set("_v", build.slice(0, 8))
  window.location.replace(url.toString())
}

export function useAppUpdate() {
  return { outdated, check: checkAppUpdate, apply: applyAppUpdate, build: currentBuild() }
}
