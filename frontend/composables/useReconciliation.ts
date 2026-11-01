import { useQuery } from '@tanstack/vue-query'
import { api } from '~/lib/api/client'
import type { ReconcileData } from '~/lib/bi'

export function useReconciliation() {
  const { session, tenant, can } = useAccess()
  const owner = computed(() => `${session.user?.id || ''}:${tenant.context?.tenant?.id || ''}:${tenant.context?.scope || ''}:${JSON.stringify(tenant.context?.permissions || {})}`)
  const canRead = computed(() => can('reconcile.read'))
  const now = new Date(new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Ho_Chi_Minh' }).format(new Date()) + 'T12:00:00')
  const ym = (date: Date) => `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}`
  const period = ref('all')
  const from = ref(ym(new Date(now.getFullYear(), now.getMonth() - 2, 1))), to = ref(ym(now))
  watch(from, value => { if (value > to.value) to.value = value })
  watch(to, value => { if (value < from.value) from.value = value })
  const parameters = computed(() => period.value === 'all' ? 'period=all' : `from=${from.value}&to=${to.value}`)
  const query = useQuery({
    queryKey: computed(() => ['/api/v1/tenant/reconcile', owner.value, parameters.value]),
    queryFn: ({ signal }) => api<{ data: ReconcileData }>(`/api/v1/tenant/reconcile?${parameters.value}`, { signal }),
    enabled: canRead,
    retry: false,
    refetchInterval: 60_000,
    refetchOnWindowFocus: true,
    // Retain the catalog while changing months, but never reuse another user's/scope's data.
    placeholderData: (previous, previousQuery) => previousQuery?.queryKey[1] === owner.value ? previous : undefined,
  })
  const data = computed(() => canRead.value ? query.data.value?.data : undefined)
  const earliest = ref(ym(new Date(now.getFullYear(), now.getMonth() - 11, 1)))
  watch(owner, () => { earliest.value = ym(new Date(now.getFullYear(), now.getMonth() - 11, 1)) })
  watch(data, value => { if (value?.from && value.from < earliest.value) earliest.value = value.from })
  const months = computed(() => {
    const first = new Date(earliest.value + '-01T12:00:00')
    const length = Math.max(12, (now.getFullYear() - first.getFullYear()) * 12 + now.getMonth() - first.getMonth() + 1)
    return Array.from({ length }, (_, i) => ym(new Date(now.getFullYear(), now.getMonth() - i, 1)))
  })
  return { owner, canRead, period, from, to, months, parameters, query, data }
}
