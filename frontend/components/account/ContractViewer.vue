<script setup lang="ts">
// The agreement as the real document (owner, 2026-10-11: "không có từng trang mà dồn hết 1 cục"): the filled .docx
// drawn page by page with its own margins, spacing and signature table, scaled down to fit a phone. Before signing,
// Party B's cell carries "KÝ TẠI ĐÂY" (the API marks the on-screen copy); tapping it starts signing.
const props = defineProps<{ src: string; version: string | number; headers?: Record<string, string> }>()
const emit = defineEmits<{ sign: [] }>()
const box = ref<HTMLElement | null>(null)
const body = ref<HTMLElement | null>(null)
const failed = ref("")
let observer: ResizeObserver | undefined

function fit() {
  const host = box.value
  const inner = body.value
  const page = inner?.querySelector<HTMLElement>("section.docx")
  if (!host || !inner || !page) return
  inner.style.zoom = "1"
  const scale = Math.min(1, (host.clientWidth - 16) / (page.offsetWidth + 2))
  inner.style.zoom = String(scale)
}

function markSign() {
  const cells = body.value?.querySelectorAll<HTMLElement>("td") ?? []
  for (const td of cells) {
    if (td.textContent?.includes("KÝ TẠI ĐÂY")) {
      td.classList.add("cv-sign")
      td.setAttribute("role", "button")
      td.setAttribute("tabindex", "0")
      td.addEventListener("click", () => emit("sign"))
      td.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); emit("sign") } })
    }
  }
}

async function render() {
  if (!body.value) return
  failed.value = ""
  try {
    const res = await fetch(props.src, { credentials: "include", headers: props.headers })
    if (!res.ok) throw new Error((await res.json().catch(() => ({})))?.error?.message || "Không mở được hợp đồng")
    const blob = await res.blob()
    const { renderAsync } = await import("docx-preview")
    body.value.innerHTML = ""
    await renderAsync(blob, body.value, undefined, { className: "docx", inWrapper: true, breakPages: true, ignoreLastRenderedPageBreak: false, renderHeaders: true, renderFooters: true, useBase64URL: true })
    markSign()
    fit()
  } catch (err) {
    failed.value = err instanceof Error ? err.message : "Không mở được hợp đồng"
  }
}

/** Scrolls to Party B's signature cell. */
function toSign() {
  const el = body.value?.querySelector<HTMLElement>(".cv-sign") ?? body.value?.querySelector<HTMLElement>("section.docx:last-of-type")
  el?.scrollIntoView({ behavior: "smooth", block: "center" })
}
/** Prints the document as drawn (the browser's "Lưu dưới dạng PDF"), one A4 page per page, for signing the PDF
 *  with the company's digital-signature token (Word on a Mac cannot add a digital signature). */
function print(title = "Hop-dong") {
  const html = body.value?.innerHTML
  if (!html) return
  const frame = document.createElement("iframe")
  frame.style.cssText = "position:fixed;right:0;bottom:0;width:0;height:0;border:0"
  document.body.appendChild(frame)
  const doc = frame.contentDocument!
  doc.open()
  doc.write(`<!doctype html><html><head><meta charset="utf-8"><title>${title.replace(/[<&]/g, "")}</title><style>@page{size:A4;margin:0}html,body{margin:0;background:#fff}.docx-wrapper{background:none!important;padding:0!important;display:block!important}.docx-wrapper>section.docx{box-shadow:none!important;margin:0!important;page-break-after:always}.cv-sign{outline:0!important;background:none!important}</style></head><body>${html}</body></html>`)
  doc.close()
  setTimeout(() => {
    frame.contentWindow?.focus()
    frame.contentWindow?.print()
    setTimeout(() => frame.remove(), 1000)
  }, 300)
}
defineExpose({ toSign, print })

onMounted(() => {
  render()
  if (box.value) {
    observer = new ResizeObserver(() => fit())
    observer.observe(box.value)
  }
})
onBeforeUnmount(() => observer?.disconnect())
watch(() => props.version, () => render())
</script>
<template>
  <div ref="box" class="cv">
    <p v-if="failed" class="cv__err">{{ failed }}</p>
    <div ref="body" class="cv__body" />
  </div>
</template>
<style scoped>
.cv { border-radius: 18px; background: #e9e7f0; overflow: hidden; min-height: 420px; }
.cv__err { margin: 0; padding: 16px; color: #c23b4e; font-size: .85rem; }
.cv__body :deep(.docx-wrapper) { background: transparent; padding: 24px 8px; gap: 20px; }
.cv__body :deep(.docx-wrapper > section.docx) { margin-bottom: 20px; box-shadow: 0 2px 6px rgba(22,19,43,.08), 0 14px 34px rgba(22,19,43,.12); }
.cv__body :deep(.cv-sign) { position: relative; cursor: pointer; background: #fff8d6 !important; outline: 3px dashed #c00000; outline-offset: -6px; animation: cv-pulse 1.6s ease-in-out infinite; }
.cv__body :deep(.cv-sign:hover) { background: #fff1a8 !important; }
@keyframes cv-pulse { 0%, 100% { outline-color: #c00000; } 50% { outline-color: #ff8a8a; } }
@media (prefers-reduced-motion: reduce) { .cv__body :deep(.cv-sign) { animation: none; } }
</style>
