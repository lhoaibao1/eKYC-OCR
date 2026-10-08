<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Clock, Save } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// How long a sign-in lasts: signed out after this long without use, and never longer than the maximum.
const client = useQueryClient()
const { can } = useAccess()
const key = ["/api/v1/tenant/session-settings"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: { idle_minutes: number; max_hours: number } }>("/api/v1/tenant/session-settings") })
const idle = ref(30)
const max = ref(12)
watch(() => query.data.value?.data, (v) => {
  if (!v) return
  idle.value = v.idle_minutes
  max.value = v.max_hours
}, { immediate: true })
const saving = ref(false)
async function save() {
  saving.value = true
  try {
    client.setQueryData(key, await api("/api/v1/tenant/session-settings", { method: "PUT", body: { idle_minutes: Number(idle.value), max_hours: Number(max.value) } }))
    await useSessionStore().load(true)
    toast({ tone: "success", title: "Đã lưu thời hạn đăng nhập", description: "Áp dụng cho phiên mới và tính lại ngay với phiên đang mở." })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <section id="session" class="nova-card ses">
    <h2><Clock :size="18" /> Thời hạn đăng nhập</h2>
    <p>Tự đăng xuất khi không dùng trong một khoảng thời gian, và không phiên nào sống quá thời hạn tối đa dù người dùng vẫn đang thao tác.</p>
    <div class="ses-grid">
      <Field label="Không hoạt động (phút)"><Input v-model="idle" type="number" min="5" max="1440" :disabled="!can('settings.manage')" /></Field>
      <Field label="Thời hạn tối đa (giờ)"><Input v-model="max" type="number" min="1" max="720" :disabled="!can('settings.manage')" /></Field>
    </div>
    <p class="ses-note">Mặc định 30 phút và 12 giờ. Ứng dụng tự đăng xuất đúng lúc; máy chủ cũng chặn phiên quá hạn dù trình duyệt đóng.</p>
    <div><Button v-if="can('settings.manage')" type="button" :disabled="saving" @click="save"><Save :size="15" /> Lưu</Button></div>
  </section>
</template>
<style scoped>
.ses { display: grid; gap: 10px; }
.ses h2 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 1rem; font-weight: 600; }
.ses p { margin: 0; font-size: .88rem; color: var(--hub-muted, var(--color-body-subtle)); }
.ses-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 12px; max-width: 440px; }
</style>
