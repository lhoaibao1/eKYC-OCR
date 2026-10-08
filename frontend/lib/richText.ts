// Campaign content used to be plain text; now it is HTML from the editor (cleaned on the server).
const escape = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;")

export function isRichHtml(s: string) {
  return /^\s*</.test(s)
}

/** Plain text (older content) becomes paragraphs; HTML is returned as it is. */
export function plainToHtml(s: string) {
  if (!s) return ""
  if (isRichHtml(s)) return s
  return s.split(/\n{2,}/).map((block) => `<p>${escape(block).replace(/\n/g, "<br>")}</p>`).join("")
}
