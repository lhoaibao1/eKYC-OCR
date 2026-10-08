// Leaving a page forgets its list filters (owner, 2026-10-05: switching tab must reset them; see useQueryFilters).
export default defineNuxtPlugin(() => {
  const router = useRouter()
  const state = useState<Record<string, unknown>>("list-filters", () => ({}))
  router.afterEach((to, from) => {
    if (to.path !== from.path && state.value[from.path]) {
      const next = { ...state.value }
      delete next[from.path]
      state.value = next
    }
  })
})
