// Shrinks an image in the browser before upload so big phone photos and PNG exports don't crawl up the
// wire. The server re-encodes anyway; this only saves upload time. GIFs and files that would not get
// smaller are sent as they are.
// trim: cut plain white / near-white bands off the edges first (banners exported on a bigger white canvas).
export async function shrinkImage(file: File, maxWidth = 3840, quality = 0.92, trim = false): Promise<File> {
  if (file.type === "image/gif" || typeof createImageBitmap !== "function") return file
  try {
    const bitmap = await createImageBitmap(file)
    const box = trim ? whiteBands(bitmap) : null
    const sx = box?.x ?? 0, sy = box?.y ?? 0
    const sw = box?.w ?? bitmap.width, sh = box?.h ?? bitmap.height
    const cropped = sw !== bitmap.width || sh !== bitmap.height
    const scale = Math.min(1, maxWidth / sw)
    if (scale === 1 && file.size < 400_000 && !cropped) {
      bitmap.close()
      return file
    }
    const width = Math.round(sw * scale)
    const height = Math.round(sh * scale)
    const canvas = document.createElement("canvas")
    canvas.width = width
    canvas.height = height
    const ctx = canvas.getContext("2d")
    if (!ctx) return file
    ctx.fillStyle = "#fff"
    ctx.fillRect(0, 0, width, height)
    ctx.imageSmoothingQuality = "high"
    ctx.drawImage(bitmap, sx, sy, sw, sh, 0, 0, width, height)
    bitmap.close()
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/jpeg", quality))
    if (!blob || (blob.size >= file.size && !cropped)) return file
    return new File([blob], `${file.name.replace(/\.[^.]+$/, "")}.jpg`, { type: "image/jpeg" })
  } catch {
    return file
  }
}

// whiteBands finds the picture inside plain near-white margins; null when there is nothing to cut.
function whiteBands(bitmap: ImageBitmap): { x: number; y: number; w: number; h: number } | null {
  const w = bitmap.width, h = bitmap.height
  const canvas = document.createElement("canvas")
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext("2d", { willReadFrequently: true })
  if (!ctx) return null
  ctx.fillStyle = "#fff"
  ctx.fillRect(0, 0, w, h)
  ctx.drawImage(bitmap, 0, 0)
  const px = ctx.getImageData(0, 0, w, h).data
  const light = (i: number) => px[i]! >= 240 && px[i + 1]! >= 240 && px[i + 2]! >= 240
  const rowWhite = (y: number) => { for (let x = 0; x < w; x += 2) if (!light((y * w + x) * 4)) return false; return true }
  const colWhite = (x: number, y0: number, y1: number) => { for (let y = y0; y < y1; y += 2) if (!light((y * w + x) * 4)) return false; return true }
  let top = 0, bottom = h
  while (top < h - 1 && rowWhite(top)) top++
  while (bottom > top + 1 && rowWhite(bottom - 1)) bottom--
  let left = 0, right = w
  while (left < w - 1 && colWhite(left, top, bottom)) left++
  while (right > left + 1 && colWhite(right - 1, top, bottom)) right--
  const cw = right - left, ch = bottom - top
  // Nothing worth cutting, or the image is mostly white (then leave it alone).
  if ((cw === w && ch === h) || cw < w * 0.4 || ch < h * 0.3) return null
  return { x: left, y: top, w: cw, h: ch }
}
