<script setup lang="ts">
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"

// Change your own sign-in email: current password now, then a link sent to the new address confirms it.
const props = defineProps<{ current: string }>()
const open = defineModel<boolean>("open", { default: false })
const email = ref("")
const password = ref("")
const busy = ref(false)
const error = ref("")
const sentTo = ref("")
watch(open, (v) => {
  if (v) {
    email.value = ""
    password.value = ""
    error.value = ""
    sentTo.value = ""
  }
})
async function submit() {
  error.value = ""
  if (!email.value.trim() || !password.value) {
    error.value = "Nhập email mới và mật khẩu hiện tại."
    return
  }
  busy.value = true
  try {
    const res = await api<{ data: { email: string } }>("/api/v1/tenant/account/email", { method: "POST", body: { email: email.value.trim(), password: password.value } })
    sentTo.value = res.data.email
  } catch (err) {
    error.value = errorMessage(err, "Không gửi được")
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <FormDialog v-model:open="open" title="Đổi email đăng nhập" :description="`Email hiện tại: ${props.current}`">
    <div v-if="sentTo" class="ec-sent">
      <p>Đã gửi đường dẫn xác nhận tới <b>{{ sentTo }}</b>. Mở thư và bấm <b>Xác nhận email mới</b> trong vòng 1 giờ.</p>
      <p class="ec-muted">Chưa xác nhận thì bạn vẫn đăng nhập bằng <b>{{ props.current }}</b> như cũ. Không thấy thư thì xem mục Spam.</p>
      <Button type="button" @click="open = false">Đóng</Button>
    </div>
    <form v-else class="ec-form" @submit.prevent="submit">
      <Field label="Email mới"><Input v-model="email" type="email" autocomplete="email" placeholder="ten@3rd-vn.io.vn" /></Field>
      <Field label="Mật khẩu hiện tại"><Input v-model="password" type="password" autocomplete="current-password" /></Field>
      <p class="ec-muted">Sau khi xác nhận, bạn đăng nhập bằng email mới, kể cả bằng nút Microsoft hoặc Google nếu email đó là tài khoản của họ. Hồ sơ thành viên đi kèm cũng đổi theo.</p>
      <Alert v-if="error" tone="danger" :title="error" />
      <Button type="submit" :disabled="busy">{{ busy ? "Đang gửi…" : "Gửi link xác nhận" }}</Button>
    </form>
  </FormDialog>
</template>
<style scoped>
.ec-form, .ec-sent { display: grid; gap: 12px; }
.ec-sent p { margin: 0; }
.ec-muted { margin: 0; font-size: .84rem; color: var(--hub-muted, var(--color-body-subtle)); }
</style>
