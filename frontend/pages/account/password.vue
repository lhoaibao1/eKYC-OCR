<script setup lang="ts">
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useQuery, useQueryClient } from "@tanstack/vue-query"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const current = ref("")
const next = ref("")
const again = ref("")
const busy = ref(false)
const queryClient = useQueryClient()
// Accounts made with Google / Microsoft / Zalo have no password anyone knows: they set one, no current password.
const account = useQuery({ queryKey: ["/api/v1/tenant/account"], queryFn: () => api<{ data: { has_password?: boolean } }>("/api/v1/tenant/account") })
const hasPassword = computed(() => account.data.value?.data.has_password !== false)
async function submit() {
  if (next.value !== again.value) {
    toast({ tone: "error", title: "Mật khẩu nhập lại không khớp" })
    return
  }
  busy.value = true
  try {
    await api("/api/v1/tenant/account/password", { method: "POST", body: { current_password: current.value, new_password: next.value } })
    const was = hasPassword.value
    current.value = ""
    next.value = ""
    again.value = ""
    await queryClient.invalidateQueries({ queryKey: ["/api/v1/tenant/account"] })
    toast({ tone: "success", title: was ? "Đã đổi mật khẩu" : "Đã đặt mật khẩu" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đổi được mật khẩu") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader
      eyebrow="Tài khoản"
      :title="hasPassword ? 'Đổi mật khẩu' : 'Đặt mật khẩu'"
      :description="hasPassword ? 'Mật khẩu mới tối thiểu 8 ký tự.' : 'Tài khoản này tạo bằng Google / Microsoft nên chưa có mật khẩu. Đặt mật khẩu (tối thiểu 8 ký tự) để đăng nhập bằng email khi cần.'"
    />
    <AccountNav />
    <form class="nova-card nova-form" @submit.prevent="submit">
      <Field v-if="hasPassword" label="Mật khẩu hiện tại"><Input v-model="current" type="password" /></Field>
      <Field label="Mật khẩu mới"><Input v-model="next" type="password" /></Field>
      <Field label="Nhập lại"><Input v-model="again" type="password" /></Field>
      <button class="btn btn--primary settings-save" type="submit" :disabled="busy || account.isPending.value">{{ hasPassword ? "Đổi mật khẩu" : "Đặt mật khẩu" }}</button>
    </form>
  </div>
</template>
<style scoped>
.settings-save { align-self: flex-start; width: auto; }
</style>
