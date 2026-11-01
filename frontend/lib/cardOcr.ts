// Reading a Vietnamese ID card (CCCD / căn cước) from photos of its two sides, on the device (tesseract.js,
// served from /ocr). The front gives number, name, birth date, sex and — on chip CCCD — the permanent address;
// the back gives the issue date, the residence on the 2024 căn cước, and the machine-readable zone (MRZ), which
// double-checks number, birth date and name. The result only pre-fills the form: the person checks it, and an
// Admin checks it against the photos.
import type { CardData } from "~/lib/cccd"
import { accentName, plainSyllable } from "~/lib/vnNames"

type Worker = Awaited<ReturnType<typeof import("tesseract.js")["createWorker"]>>
const workers: Record<string, Promise<Worker>> = {}
// Vietnamese uses the accurate ("best") model — about 12 MB, fetched once and kept by the browser; the MRZ only
// needs the small English one.
function worker(lang: "vie" | "eng") {
  workers[lang] ??= import("tesseract.js").then(({ createWorker }) =>
    createWorker(lang, 1, { workerPath: "/ocr/worker.min.js", corePath: "/ocr/", langPath: lang === "vie" ? "/ocr/best" : "/ocr", gzip: true, workerBlobURL: false }),
  )
  return workers[lang]!
}

// Starts downloading the readers early (while the person is still photographing the card).
export function warmUpOcr() {
  void worker("vie").catch(() => {})
  void worker("eng").catch(() => {})
}

// A cleaner copy for OCR: at most 1800 px wide, grey, contrast stretched.
async function prepared(file: Blob, crop?: { y: number; h: number }): Promise<HTMLCanvasElement> {
  const bitmap = await createImageBitmap(file)
  const sy = crop ? bitmap.height * crop.y : 0
  const sh = crop ? bitmap.height * crop.h : bitmap.height
  const scale = Math.min(1, 1800 / bitmap.width)
  const canvas = document.createElement("canvas")
  canvas.width = Math.round(bitmap.width * scale)
  canvas.height = Math.round(sh * scale)
  const ctx = canvas.getContext("2d", { willReadFrequently: true })!
  ctx.drawImage(bitmap, 0, sy, bitmap.width, sh, 0, 0, canvas.width, canvas.height)
  bitmap.close()
  const img = ctx.getImageData(0, 0, canvas.width, canvas.height)
  const d = img.data
  let lo = 255, hi = 0
  const grey = new Uint8ClampedArray(d.length / 4)
  for (let i = 0; i < grey.length; i++) {
    const g = 0.299 * d[i * 4]! + 0.587 * d[i * 4 + 1]! + 0.114 * d[i * 4 + 2]!
    grey[i] = g
    if (g < lo) lo = g
    if (g > hi) hi = g
  }
  const span = Math.max(1, hi - lo)
  for (let i = 0; i < grey.length; i++) {
    const v = ((grey[i]! - lo) * 255) / span
    d[i * 4] = d[i * 4 + 1] = d[i * 4 + 2] = v
  }
  ctx.putImageData(img, 0, 0)
  return canvas
}

const DATE = /(\d{1,2})\s*[/.\-]\s*(\d{1,2})\s*[/.\-]\s*((?:19|20)\d{2})/
const DATES = new RegExp(DATE.source, "g")
// OCR reads 0 as O and 1 as l / I inside numbers; put them back where digits surround them.
const digits = (s: string) => s.replace(/(?<=[\d/.\-\s])[Oo](?=[\d/.\-])|(?<=\d)[Oo]|[Oo](?=\d)/g, "0").replace(/(?<=\d)[lI|](?=[\d/])|(?<=[/])[lI|]/g, "1")
const iso = (m: RegExpMatchArray | null) => (m ? `${m[3]}-${m[2]!.padStart(2, "0")}-${m[1]!.padStart(2, "0")}` : "")
const joinDigits = (s: string) => s.replace(/(\d)[ .](?=\d)/g, "$1")
const clean = (s: string) => s.replace(/\s+/g, " ").trim()
const NAME_LABEL = /(họ[\s,]*(chữ\s*đệm)?[\s,]*(và)?\s*tên|full\s*name)/i
const LABEL = /(họ[\s,]*(chữ\s*đệm)?[\s,]*(và)?\s*tên|full\s*name|ngày\s*sinh|date\s*of\s*birth|giới\s*tính|sex|quốc\s*tịch|nationality|quê\s*quán|place\s*of\s*origin|nơi\s*(thường\s*trú|cư\s*trú|đăng\s*ký)|place\s*of\s*(residence|birth)|có\s*giá\s*trị|date\s*of\s*expiry|ngày.*hết\s*hạn|đặc\s*điểm|personal\s*identification)/i

function after(lines: string[], label: RegExp, take = 1): string {
  const i = lines.findIndex((l) => label.test(l))
  if (i < 0) return ""
  const rest = lines[i]!.replace(/^.*?[:：]/, "").replace(label, "")
  const parts = [/[\p{L}\d]{2,}/u.test(rest) ? rest : ""]
  for (let j = i + 1; j < lines.length && parts.filter(Boolean).length < take; j++) {
    if (LABEL.test(lines[j]!)) break
    // keep only lines that read as words (at least two words of 2+ letters, mostly letters) — not photo noise
    const words = lines[j]!.match(/[\p{L}\d]{2,}/gu) ?? []
    const letters = (lines[j]!.match(/[\p{L}\d]/gu) ?? []).length
    if (words.length < 2 || letters < lines[j]!.replace(/\s/g, "").length * 0.7) continue
    parts.push(lines[j]!)
  }
  return clean(parts.filter(Boolean).slice(0, take).join(", ").replace(/\s*,[\s,]*/g, ", ")).replace(/[,\s]*[^\p{L}\d,.\s/-]+.*$/u, "")
}

function upperName(s: string) {
  const name = clean(s.replace(/[^\p{L}\s]/gu, " "))
  return name.split(" ").length >= 2 ? name.toLocaleUpperCase("vi") : ""
}

function fold(s: string) {
  return s.normalize("NFD").replace(/[̀-ͯ]/g, "").replace(/đ/gi, "D").toUpperCase().replace(/[^A-Z ]/g, "").replace(/\s+/g, " ").trim()
}

// One word of the MRZ name. The filler "<" right after the last name is often read as a letter (K, C, X, L, E…),
// gluing junk to the word: LUAN<<<< came out "LUANK" and the whole word was dropped, so "LÊ VĂN LUÂN" became
// "LÊ VĂN" (owner, 2026-10-09). Such a word is cut back to the longest start that is a Vietnamese syllable.
function mrzWord(w: string): string {
  if (!w) return ""
  if (plainSyllable(w)) return w
  for (let n = w.length - 1; n >= 1; n--) {
    const head = w.slice(0, n)
    if (/^[KCXLEI]+$/.test(w.slice(n)) && plainSyllable(head)) return head
  }
  return ""
}

type MRZ = { id: string; dob: string; sex: string; name: string }
export function parseMRZ(text: string): MRZ | null {
  const lines = text.split("\n").map((l) => l.replace(/\s/g, "").toUpperCase()).filter((l) => l.includes("<") && l.length >= 20)
  const all = lines.join("\n").replace(/O(?=\d)|(?<=\d)O/g, "0")
  const id = all.match(/IDVNM\d{9}\d(\d{12})/)?.[1] ?? ""
  const l2 = all.match(/(\d{2})(\d{2})(\d{2})\d([MF<])(\d{6})\d/)
  let dob = ""
  if (l2) {
    const yy = Number(l2[1])
    dob = `${yy > new Date().getFullYear() % 100 ? 1900 + yy : 2000 + yy}-${l2[2]}-${l2[3]}`
  }
  // Line 3 is SURNAME<<GIVEN<NAMES<<<… — after the given names comes filler, which OCR sometimes reads as letters
  // ("…<<BY<<"); only words that can be Vietnamese count.
  const nameLine = lines.find((l) => /^[A-Z<]{10,}$/.test(l) && l.includes("<<") && !l.startsWith("IDVNM"))
  // Surname and given names are the first two parts; a later part still counts while it reads as real syllables
  // of two letters or more (a "<" between given names misread as "<<" split them), and the first part that does
  // not (filler noise such as "K", "BY", "E") ends the name.
  const parts = nameLine ? nameLine.replace(/^<+/, "").split(/<<+/) : []
  const words: string[] = []
  for (const [k, part] of parts.entries()) {
    const ws = part.split("<").map(mrzWord).filter(Boolean)
    if (k >= 2 && (!ws.length || ws.some((w) => w.length < 2))) break
    words.push(...ws)
  }
  const name = words.join(" ")
  if (!id && !dob && !name) return null
  return { id, dob, sex: l2?.[4] === "F" ? "Nữ" : l2?.[4] === "M" ? "Nam" : "", name }
}

export type OcrProgress = (step: string) => void

export async function readCard(front: Blob, back: Blob, progress: OcrProgress = () => {}): Promise<Partial<CardData>> {
  progress("Đang tải bộ đọc chữ…")
  const vie = await worker("vie")
  progress("Đang đọc mặt trước…")
  const f = (await vie.recognize(await prepared(front))).data.text
  progress("Đang đọc mặt sau…")
  const b = (await vie.recognize(await prepared(back))).data.text
  const eng = await worker("eng")
  await eng.setParameters({ tessedit_char_whitelist: "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789<" })
  const mrzText = (await eng.recognize(await prepared(back, { y: 0.55, h: 0.45 }))).data.text
  // An uploaded photo may show more than the card, so if the bottom strip has no MRZ, read the whole side.
  const mrz = parseMRZ(mrzText) ?? parseMRZ((await eng.recognize(await prepared(back))).data.text)

  const fl = f.split("\n").map(clean).filter(Boolean)
  const bl = b.split("\n").map(clean).filter(Boolean)
  const out: Partial<CardData> = {}
  out.id_number = joinDigits(f).match(/(?<!\d)(\d{12})(?!\d)/)?.[1] || mrz?.id || ""
  out.full_name = pickName(fl, mrz?.name ?? "")
  const dobLine = fl.find((l) => /(ngày\s*sinh|date\s*of\s*birth)/i.test(l)) ?? ""
  out.date_of_birth = iso(digits(dobLine).match(DATE)) || mrz?.dob || iso(digits(f).match(DATE))
  // Sex: the MRZ (M / F) is reliable; else the word right after the label (not "Việt Nam" further along).
  const sexWord = f.match(/(gi[ớo]i\s*t[íi]nh|sex)[^:\n]*[:：]?\s*(n[ữu]|nam)(?![\p{L}])/iu)?.[2] ?? ""
  out.gender = mrz?.sex || (/^n[ữu]$/i.test(sexWord) ? "Nữ" : /^nam$/i.test(sexWord) ? "Nam" : "")
  const RESIDENCE = /n[ơo]i\s*(th[ưu][ờơo]ng|c[ưu])\s*tr[úu]|place\s*of\s*res/i
  out.address = after(fl, RESIDENCE, 2) || after(bl, RESIDENCE, 2)
  // Issue date: on the line that names it; else any date on the back that is neither the birth date nor in the
  // future, and at least 14 years after birth (the expiry date on the card is in the future).
  const bd = digits(b)
  const issueLine = bd.split("\n").find((l) => /(ng[àa]y\s*c[ấa]p|date\s*of\s*issue|date,?\s*month,?\s*year|ng[àa]y,?\s*th[áa]ng,?\s*n[ăa]m)/i.test(l) && DATE.test(l))
  const today = new Date().toISOString().slice(0, 10)
  const plausible = (d: string) => d && d <= today && d !== out.date_of_birth && (!out.date_of_birth || d >= `${Number(out.date_of_birth.slice(0, 4)) + 14}${out.date_of_birth.slice(4)}`)
  out.issue_date = [iso((issueLine ?? "").match(DATE)), ...[...bd.matchAll(DATES)].map((m) => iso(m))].find(plausible) || ""
  return out
}

// The name. The MRZ spells it reliably but without accents; the front has the accents but OCR often garbles
// them. So the MRZ decides the letters; each word takes its accented form from the front when the front has that
// same word, else from the list of name syllables (lib/vnNames). With no MRZ, the front's line is used only if
// every word looks like a Vietnamese syllable.
const SYLLABLE = /^[A-ZÀÁẢÃẠĂẰẮẲẴẶÂẦẤẨẪẬĐÈÉẺẼẸÊỀẾỂỄỆÌÍỈĨỊÒÓỎÕỌÔỒỐỔỖỘƠỜỚỞỠỢÙÚỦŨỤƯỪỨỬỮỰỲÝỶỸỴ]{1,7}$/
// The card's own printed words (title, motto, labels). OCR without the "Họ và tên" label once took the title
// "CĂN CƯỚC CÔNG DÂN" for the name (2026-10-07). Lines with them are never the name; the form refuses a name made
// of the words no person is called (the motto words — Hạnh Phúc, Việt Nam… — can be real names, so only lines skip them).
const CARD_ONLY = /\b(CUOC|CONG DAN|CONG HOA|XA HOI|CHU NGHIA|IDENTITY|CITIZEN|REPUBLIC|SOCIALIST|CARD|NGAY SINH|GIOI TINH|QUOC TICH|QUE QUAN|THUONG TRU)\b/
const CARD_LINE = /\b(DOC LAP|TU DO|HANH PHUC|VIET NAM)\b/
export function looksLikeCardText(name: string): boolean {
  return CARD_ONLY.test(fold(name))
}
export function pickName(lines: string[], mrzName: string): string {
  const i = lines.findIndex((l) => NAME_LABEL.test(l))
  // No label read: the name is the line just above the birth date, never the card's title lines.
  const dob = lines.findIndex((l) => /(ngày\s*sinh|date\s*of\s*birth)/i.test(l))
  const fallback = (dob > 0 ? [lines[dob - 1]!, lines[dob - 2] ?? ""] : lines).filter((l) => !looksLikeCardText(l) && !CARD_LINE.test(fold(l)))
  const candidates = i < 0 ? fallback : [lines[i]!.replace(/^.*?[:：]/, ""), lines[i + 1] ?? "", lines[i + 2] ?? ""]
  const words = candidates.flatMap((l) => (l.toLocaleUpperCase("vi").match(/[\p{L}]+/gu) ?? []))
  // The front's name line, when every word on it is a Vietnamese syllable.
  let front = ""
  for (const line of candidates) {
    const name = upperName(line)
    if (name && name.split(" ").every((w) => SYLLABLE.test(w))) {
      front = name
      break
    }
  }
  if (mrzName) {
    const fromMrz = mrzName
      .split(/\s+/)
      .map((w) => words.find((f) => SYLLABLE.test(f) && fold(f) === w) ?? accentName(w))
      .join(" ")
    // The MRZ lost a word (misread strip) but the front reads the same name with more words: the front is right.
    const f = front.split(" ")
    const m = mrzName.split(/\s+/)
    if (f.length > m.length && m.every((w, k) => fold(f[k]!) === w)) return front
    return fromMrz
  }
  return front
}

