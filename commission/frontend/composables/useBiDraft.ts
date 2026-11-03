import { toast } from '~/stores/toast'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'

/** Keep a financial draft intact while background queries refresh. */
export function useBiDraft(snapshot: () => string, busy = ref(false)) {
  const baseline = ref(snapshot())
  const dirty = computed(() => snapshot() !== baseline.value)
  const markClean = () => { baseline.value = snapshot() }
  async function confirmDiscard() {
    if (busy.value) { toast({ tone: 'info', title: 'Đang lưu, vui lòng đợi hoàn tất.' }); return false }
    if (!dirty.value) return true
    return askConfirm({ kind: 'warning', title: 'Bạn có thay đổi chưa lưu', body: 'Rời màn hình sẽ bỏ các thay đổi đang nhập.', ok: 'Bỏ thay đổi', cancel: 'Tiếp tục sửa' })
  }
  onBeforeRouteLeave(confirmDiscard)
  onBeforeRouteUpdate((to, from) => to.fullPath === from.fullPath || confirmDiscard())
  function unload(event: BeforeUnloadEvent) { if (dirty.value) { event.preventDefault(); event.returnValue = '' } }
  onMounted(() => window.addEventListener('beforeunload', unload))
  onBeforeUnmount(() => window.removeEventListener('beforeunload', unload))
  return { dirty, markClean, confirmDiscard }
}
