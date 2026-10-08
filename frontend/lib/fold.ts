/** Lowercases and strips Vietnamese accents so "ha noi" matches "Hà Nội". */
export function fold(text: string) {
  return text.normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/đ/g, "d").replace(/Đ/g, "D").toLowerCase().trim()
}
