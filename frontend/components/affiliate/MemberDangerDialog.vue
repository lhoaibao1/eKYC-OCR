<script setup lang="ts">
import { Lock, LockOpen, Trash2, TriangleAlert } from "lucide-vue-next"
import { useQueryClient } from "@tanstack/vue-query"
import { api, ApiError } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Delete or lock a member. Deleting is for people who never used the system (a mistaken or test account): a member with
// orders, clicks, commission or payouts on record can't be deleted — that history is money — so the answer there is to
// lock the account (they can no longer sign in; nothing is lost; it can be undone).
const props = defineProps<{ id: string; name: string; email: string; code?: string; locked?: boolean }>()
const open = defineModel<boolean>("open", { default: false })
const emit = defineEmits<{ deleted: []; changed: [] }>()
const client = useQueryClient()
const busy = ref(false)
const problem = ref<{ code: string; message: string } | null>(null)
watch(open, (v) => v && (problem.value = null))

async function refresh() {
  await Promise.all([
    client.invalidateQueries({ queryKey: ["/api/v1/publishers"] }),
    client.invalidateQueries({ queryKey: ["/api/v1/tenant/members"] }),
    client.invalidateQueries({ queryKey: ["/api/v1/tenant/groups"] }),
    client.invalidateQueries({ queryKey: [`/api/v1/publishers/${props.id}/profile`] }),
  ])
}
async function destroy() {
  busy.value = true
  problem.value = null
  try {
    await api(`/api/v1/publishers/${props.id}`, { method: "DELETE" })
    await refresh()
    open.value = false
    toast({ tone: "success", title: "Đã xóa thành viên", description: props.email })
    emit("deleted")
  } catch (err) {
    problem.value = { code: err instanceof ApiError ? err.code : "", message: errorMessage(err, "Không xóa được") }
  } finally {
    busy.value = false
  }
}
async function lock(locked: boolean) {
  busy.value = true
  problem.value = null
  try {
    await api(`/api/v1/publishers/${props.id}/access`, { method: "PUT", body: { locked } })
    await refresh()
    open.value = false
    toast({ tone: "success", title: locked ? "Đã khóa tài khoản" : "Đã mở khóa tài khoản", description: props.email })
    emit("changed")
  } catch (err) {
    problem.value = { code: err instanceof ApiError ? err.code : "", message: errorMessage(err, "Không thực hiện được") }
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <FormDialog v-model:open="open" :title="locked ? 'Tài khoản đang bị khóa' : 'Xóa hoặc khóa thành viên'" :description="`${name} · ${email}`">
    <div class="md">
      <p v-if="locked" class="md-info"><Lock :size="16" /> Người này không đăng nhập được. Mở khóa để họ dùng lại, hoặc xóa hẳn nếu chưa từng dùng hệ thống.</p>
      <template v-else>
        <section class="md-box">
          <h3><Lock :size="16" /> Khóa tài khoản</h3>
          <p>Người này <b>không đăng nhập được nữa</b> và mọi phiên đang mở bị đăng xuất. Giữ nguyên toàn bộ đơn, click, hoa hồng. Mở khóa được bất cứ lúc nào.</p>
          <Button type="button" variant="outline" :disabled="busy" @click="lock(true)">Khóa tài khoản</Button>
        </section>
      </template>
      <section v-if="locked" class="md-box">
        <h3><LockOpen :size="16" /> Mở khóa</h3>
        <Button type="button" variant="outline" :disabled="busy" @click="lock(false)">Mở khóa tài khoản</Button>
      </section>
      <section class="md-box md-box--danger">
        <h3><Trash2 :size="16" /> Xóa vĩnh viễn</h3>
        <p>Xóa hồ sơ, tài khoản đăng nhập, ảnh đại diện, ảnh CCCD và phân quyền của <b>{{ name }}</b><template v-if="code"> ({{ code }})</template>. <b>Không khôi phục được.</b></p>
        <p class="md-note">Chỉ xóa được người chưa có đơn, click, hoa hồng hay thanh toán nào. Không xóa được chính bạn hay admin cuối cùng.</p>
        <p v-if="problem" class="md-problem"><TriangleAlert :size="15" /> {{ problem.message }}</p>
        <div class="md-actions">
          <Button type="button" :disabled="busy" class="md-delete" @click="destroy"><Trash2 :size="15" /> {{ busy ? "Đang xóa…" : "Xóa vĩnh viễn" }}</Button>
          <Button v-if="problem?.code === 'has_data' && !locked" type="button" variant="outline" :disabled="busy" @click="lock(true)"><Lock :size="15" /> Khóa thay vì xóa</Button>
        </div>
      </section>
    </div>
  </FormDialog>
</template>
<style scoped>
.md { display: grid; gap: 14px; }
.md-info { display: flex; align-items: center; gap: 8px; margin: 0; padding: 10px 12px; border-radius: 10px; background: rgba(217, 119, 6, .1); color: #b45309; font-size: .9rem; }
.md-box { display: grid; gap: 8px; padding: 14px 16px; border-radius: 14px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.md-box h3 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: .95rem; font-weight: 700; color: var(--hub-text, inherit) !important; }
.md-box p { margin: 0; font-size: .9rem; line-height: 1.5; }
.md-box > :is(button, .md-actions) { justify-self: start; }
.md-box--danger { border-color: rgba(220, 38, 38, .35); background: rgba(220, 38, 38, .04); }
.md-note { color: var(--hub-muted, var(--color-body-subtle)); font-size: .82rem !important; }
.md-problem { display: flex; align-items: center; gap: 6px; padding: 8px 10px; border-radius: 8px; background: rgba(220, 38, 38, .1); color: #dc2626; font-size: .88rem !important; }
.md-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.md-delete { background: #dc2626 !important; color: #fff !important; }
</style>
