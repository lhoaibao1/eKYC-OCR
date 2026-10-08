// Uploads accept any picture the browser can open (owner, 2026-10-01). PNG, JPEG and GIF go up as they are (a GIF
// keeps its animation); anything else — WebP, AVIF, BMP, SVG, ICO, HEIC (Safari) … — is redrawn to PNG here, so the
// server only ever receives the three formats it stores.
const kept = new Set(["image/png", "image/jpeg", "image/gif"])

export const imageAccept = "image/*,.heic,.heif,.avif,.webp,.svg,.bmp,.ico"

function loadImage(url: string) {
  return new Promise<HTMLImageElement>((resolve, reject) => {
    const img = new Image()
    img.onload = () => resolve(img)
    img.onerror = () => reject(new Error("decode"))
    img.src = url
  })
}

export async function normalizeImage(file: File, maxSide = 4096): Promise<File> {
  if (kept.has(file.type)) return file
  const url = URL.createObjectURL(file)
  try {
    const img = await loadImage(url).catch(() => {
      throw new Error(/hei[cf]/i.test(file.type + file.name) ? "Trình duyệt này không mở được ảnh HEIC. Hãy chụp/xuất sang JPG hoặc PNG (hoặc dùng Safari)." : "Không đọc được file ảnh này.")
    })
    let w = img.naturalWidth || 512
    let h = img.naturalHeight || 512
    const k = Math.min(1, maxSide / Math.max(w, h))
    w = Math.round(w * k)
    h = Math.round(h * k)
    const canvas = document.createElement("canvas")
    canvas.width = w
    canvas.height = h
    canvas.getContext("2d")!.drawImage(img, 0, 0, w, h)
    const blob = await new Promise<Blob | null>((r) => canvas.toBlob(r, "image/png"))
    if (!blob) throw new Error("Không chuyển được ảnh.")
    return new File([blob], `${file.name.replace(/\.[^.]+$/, "") || "image"}.png`, { type: "image/png" })
  } finally {
    URL.revokeObjectURL(url)
  }
}
