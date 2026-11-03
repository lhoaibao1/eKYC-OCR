// Phone layout switch for pages that have their own phone screen (owner, 2026-10-09). The app is a SPA, so this is
// known before the first paint; it follows rotation / window resizes.
export function usePhone() {
  const phone = ref(import.meta.client && window.matchMedia("(max-width: 767px)").matches)
  if (import.meta.client) {
    const mq = window.matchMedia("(max-width: 767px)")
    const on = () => (phone.value = mq.matches)
    onMounted(() => mq.addEventListener("change", on))
    onBeforeUnmount(() => mq.removeEventListener("change", on))
  }
  return phone
}
