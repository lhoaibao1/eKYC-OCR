// Reading the QR code printed on a Vietnamese chip ID card (CCCD). Its text is
//   <CCCD>|<old CMND>|<full name>|<birth ddmmyyyy>|<gender>|<permanent address>|<issue ddmmyyyy>
// Decoding runs in the browser with zxing (WebAssembly, served from this site), so the photo is only sent when
// the person submits it. The server parses the same QR text again and does not trust these fields.
import { prepareZXingModule, readBarcodes } from "zxing-wasm/reader"

export type CardData = {
  id_number: string
  old_id_number: string
  full_name: string
  date_of_birth: string // yyyy-mm-dd
  gender: string
  address: string
  issue_date: string // yyyy-mm-dd
}

let prepared = false
function prepare() {
  if (prepared) return
  prepared = true
  prepareZXingModule({ overrides: { locateFile: (path: string) => (path.endsWith(".wasm") ? "/zxing_reader.wasm?v=3.1.4" : path) } })
}

const day = (s = "") => (/^\d{8}$/.test(s.trim()) ? `${s.slice(4, 8)}-${s.slice(2, 4)}-${s.slice(0, 2)}` : "")

export function parseCardQR(text: string): CardData | null {
  const p = text.trim().split("|").map((x) => x.trim())
  if (p.length < 7 || !/^\d{12}$/.test(p[0] ?? "")) return null
  const data = { id_number: p[0]!, old_id_number: p[1] ?? "", full_name: p[2] ?? "", date_of_birth: day(p[3]), gender: p[4] ?? "", address: p[5] ?? "", issue_date: day(p[6]) }
  return data.full_name && data.date_of_birth ? data : null
}

// Finds the card's QR in a photo; returns its raw text, or "" when there is none. A phone photo is large and the
// QR small, so after the whole photo it tries a smaller copy and each quarter of it (the QR sits in a corner).
export async function readCardQR(file: Blob): Promise<string> {
  prepare()
  const opts = { formats: ["QRCode" as const], tryHarder: true, tryRotate: true, tryInvert: true, tryDownscale: true, maxNumberOfSymbols: 3 }
  const found = (results: { isValid: boolean; text: string }[]) => results.find((r) => r.isValid && parseCardQR(r.text))?.text ?? ""
  let text = found(await readBarcodes(file, opts))
  if (text || typeof createImageBitmap !== "function") return text
  const bitmap = await createImageBitmap(file)
  try {
    for (const view of cardViews(bitmap)) {
      text = found(await readBarcodes(view, opts))
      if (text) return text
    }
  } finally {
    bitmap.close()
  }
  return ""
}

// Pieces of a photo to search: the whole card at 1600 px, each quarter, then the corners where the QR sits on
// the chip card (top right of the front, top left of the back of the 2024 card) enlarged, since the code is small.
export function cardViews(bitmap: ImageBitmap): ImageData[] {
  const out: ImageData[] = []
  const draw = (sx: number, sy: number, sw: number, sh: number, width: number) => {
    const scale = Math.min(3, width / sw)
    const canvas = document.createElement("canvas")
    canvas.width = Math.round(sw * scale)
    canvas.height = Math.round(sh * scale)
    const ctx = canvas.getContext("2d", { willReadFrequently: true })
    if (!ctx) return
    ctx.imageSmoothingQuality = "high"
    ctx.drawImage(bitmap, sx, sy, sw, sh, 0, 0, canvas.width, canvas.height)
    out.push(ctx.getImageData(0, 0, canvas.width, canvas.height))
  }
  const { width: w, height: h } = bitmap
  draw(0, 0, w, h, 1600)
  for (const [x, y] of [[0.45, 0], [0, 0], [0.45, 0.45], [0, 0.45]] as const) draw(w * x, h * y, w * 0.55, h * 0.55, 1200)
  for (const [x, y] of [[0.62, 0], [0, 0], [0.62, 0.05], [0.02, 0.05]] as const) draw(w * x, h * y, w * 0.36, h * 0.5, 900)
  return out
}
