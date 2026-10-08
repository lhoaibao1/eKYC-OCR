<script setup lang="ts">
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useAccount } from "~/composables/useAccount"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { form, pending, load } = useAccount()
const token = ref("")
const busy = ref(false)
onMounted(() => { load().catch((err) => toast({ tone: "error", title: errorMessage(err, "Không tải được") })) })
async function rotate() {
  busy.value = true
  try {
    const res = await api<{ data: { prefix: string; token: string } }>("/api/v1/tenant/account/api-key", { method: "POST" })
    form.api_key_prefix = res.data.prefix
    token.value = res.data.token
    toast({ tone: "success", title: "Đã tạo key. Chỉ hiện một lần." })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tạo được key") })
  } finally {
    busy.value = false
  }
}
async function revoke() {
  busy.value = true
  try {
    await api("/api/v1/tenant/account/api-key", { method: "DELETE" })
    form.api_key_prefix = ""
    token.value = ""
    toast({ tone: "success", title: "Đã thu hồi key" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thu hồi được") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Tài khoản" title="API key cá nhân" description="Key gắn với tài khoản đang đăng nhập. Bản đầy đủ chỉ hiện ngay sau khi tạo." />
    <AccountNav />
    <LoadingState v-if="pending" />
    <section v-else class="nova-card grid gap-3">
      <p>Đang dùng: {{ form.api_key_prefix || "chưa có" }}</p>
      <p v-if="token" class="nova-pagehead__desc">{{ token }}</p>
      <div class="flex gap-2">
        <button class="btn btn--primary" type="button" :disabled="busy" @click="rotate">Tạo key mới</button>
        <button class="btn btn--outline" type="button" :disabled="busy || !form.api_key_prefix" @click="revoke">Thu hồi</button>
      </div>
    </section>
  </div>
</template>
