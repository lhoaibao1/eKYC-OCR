<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { errorMessage } from "~/lib/feedback"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const token = ref("")
const orderId = ref("")
const status = ref("pending")
const sale = ref("0")
const result = ref("")
const sending = ref(false)
async function send() {
  result.value = ""
  sending.value = true
  try {
    const params = new URLSearchParams({ external_order_id: orderId.value, status: status.value, sale_amount: sale.value })
    const res = await fetch(`/api/v1/postbacks/${encodeURIComponent(token.value)}?${params.toString()}`)
    const text = await res.text()
    result.value = `${res.status} ${text.slice(0, 400)}`
    await client.invalidateQueries({ queryKey: ["/api/v1/conversions"] })
  } catch (err) {
    result.value = errorMessage(err, "Gửi không thành công")
  } finally {
    sending.value = false
  }
}
</script>
<template>
  <div class="grid max-w-xl gap-4">
    <PageHeader eyebrow="Công cụ" title="Kiểm tra Postback" description="Gửi một Postback nhận vào thật. Token là token hiện lúc tạo chiến dịch. Thao tác này tạo hoặc cập nhật chuyển đổi. Đây không phải mô phỏng." />
    <Card class="grid gap-3 p-4">
      <Field label="Token Postback"><Input v-model="token" autocomplete="off" /></Field>
      <Field label="Mã đơn"><Input v-model="orderId" /></Field>
      <Field label="Trạng thái"><Input v-model="status" /></Field>
      <Field label="Giá trị đơn (đồng)"><Input v-model="sale" inputmode="numeric" /></Field>
      <Button type="button" :disabled="sending || !token || !orderId" @click="send">Gửi Postback</Button>
      <Alert v-if="result" tone="info" title="Phản hồi">{{ result }}</Alert>
    </Card>
  </div>
</template>
