import type { Ref } from "vue"

/** Phân trang cho danh sách tự vẽ (owner, 2026-10-23: "k có phân trang"): the same Trước / Sau / Dòng bar as the
 * tables. Use: `const p = usePager(list)`, draw `p.rows`, then `<ListPager :pager="p" />`. */
export function usePager<T>(list: Ref<T[]>, size = 10) {
  const page = ref(0)
  const pageSize = ref(size)
  const total = computed(() => list.value.length)
  const pages = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)))
  // The page in use, kept inside the list when it shrinks (computed, so nothing reads the list before it is drawn).
  const at = computed(() => Math.min(page.value, pages.value - 1))
  const rows = computed(() => list.value.slice(at.value * pageSize.value, (at.value + 1) * pageSize.value))
  const bar = computed(() => ({
    start: total.value ? at.value * pageSize.value + 1 : 0,
    end: Math.min(total.value, (at.value + 1) * pageSize.value),
    total: total.value,
    pageSize: pageSize.value,
    canPrevious: at.value > 0,
    canNext: at.value < pages.value - 1,
  }))
  return reactive({
    rows,
    bar,
    total,
    size: pageSize,
    prev: () => { page.value = Math.max(0, at.value - 1) },
    next: () => { page.value = Math.min(pages.value - 1, at.value + 1) },
    setSize: (n: number) => { pageSize.value = n; page.value = 0 },
    reset: () => { page.value = 0 },
  })
}
