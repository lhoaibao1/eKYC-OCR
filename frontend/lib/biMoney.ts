/** Whole đồng, accepting plain digits or grouped Vietnamese thousands; reject malformed input. */
export function biMoney(value: string): number | null {
  const text=value.trim().replace(/\s*(?:₫|đ|VND)$/i,'').trim()
  if(!text)return null
  if(!/^\d+$/.test(text)&&!/^\d{1,3}(?:[., ]\d{3})+$/.test(text))throw new Error('Số tiền phải là số nguyên đồng, ví dụ 1.250.000.')
  const number=Number(text.replace(/[., ]/g,''))
  if(!Number.isSafeInteger(number)||number>9_000_000_000_000_000)throw new Error('Số tiền vượt giới hạn hỗ trợ.')
  return number
}
export function biVAT(amount:number,mode:string,bps:number){
 const part=(n:number,d:number)=>Math.floor(amount/d)*n+Math.floor(((amount%d)*n+d/2)/d)
 // "tncn": Không VAT, trừ TNCN — the rate is the personal income tax withheld; base = what is received.
 const tncn=mode==='tncn'?part(bps,10000):0
 const vat=mode==='exclusive'?part(bps,10000):mode==='inclusive'?part(bps,10000+bps):0
 return {base:mode==='inclusive'?amount-vat:amount-tncn,vat,total:mode==='exclusive'?amount+vat:amount,tncn}
}

/** Group whole đồng with dots: "1250000" → "1.250.000" (empty stays empty). */
export function groupMoney(text: string): string {
  const digits = text.replace(/\D/g, "").replace(/^0+(?=\d)/, "")
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ".")
}

/**
 * v-money: a money box groups thousands while it is typed in (owner, 2026-10-31: "số tiền khi gõ nó tự .000.000
 * chứ"), keeping the caret after the same digit. Works with v-model: the grouped text is sent as a new input event.
 */
export const vMoney = {
  mounted(el: HTMLInputElement) {
    el.addEventListener("input", () => {
      const grouped = groupMoney(el.value)
      if (grouped === el.value) return
      const right = el.value.slice(el.selectionStart ?? el.value.length).replace(/\D/g, "").length
      el.value = grouped
      let at = grouped.length
      for (let seen = 0; at > 0 && seen < right; at--) if (/\d/.test(grouped[at - 1]!)) seen++
      if (right === 0) at = grouped.length
      el.setSelectionRange(at, at)
      el.dispatchEvent(new Event("input"))
    })
    if (el.value) el.value = groupMoney(el.value)
  },
}
