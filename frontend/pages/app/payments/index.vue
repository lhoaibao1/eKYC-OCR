<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { payoutSchema } from "~/schemas/affiliate"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { statusBadge, statusLabel } from "~/lib/affiliate/present"
import { formatMinor } from "~/lib/format/money"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const names = useNetworkNames()
const { can } = useAccess()
const open = ref(false)
const formError = ref("")
const notice = ref("")
const publishers = useRecordOptions("/api/v1/publishers", open)
const columns = [
  { id: "publisher", header: "Publisher", accessorFn: (row: Record<string, unknown>) => names.publisher(row.publisher_id) },
  { accessorKey: "amount", header: "Thanh toán", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
]
const { handleSubmit, errors, defineField, isSubmitting, meta, resetForm } = useForm({ validationSchema: toTypedSchema(payoutSchema) })
const [publisherId, publisherAttrs] = defineField("publisher_id")
const [key, keyAttrs] = defineField("idempotency_key")
const submit = handleSubmit(async (values) => {
  formError.value = ""
  notice.value = ""
  try {
    const res = await api<{ data: { amount: number; status: string } }>("/api/v1/payouts", {
      method: "POST",
      body: { publisher_id: values.publisher_id },
      headers: { "Idempotency-Key": values.idempotency_key },
    })
    notice.value = `Đã ghi ${formatMinor(res.data.amount)}, trạng thái ${statusLabel(res.data.status)}.`
    await client.invalidateQueries({ queryKey: ["/api/v1/payouts"] })
    toast({ tone: "success", title: "Đã ghi thanh toán", description: notice.value })
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được thanh toán")
    toast({ tone: "error", title: formError.value })
  }
})
function finish() {
  notice.value = ""
  resetForm()
  open.value = false
}
</script>
<template>
  <RecordPage title="Thanh toán" module="payments" path="/api/v1/payouts" :columns="columns" description="Chi trả cho Publisher. Số tiền là tổng hoa hồng đủ điều kiện do máy chủ khóa, không phải hóa đơn. Kỳ và thời điểm trả không có trên danh sách này." search publishers>
    <template #actions>
      <FormDialog v-if="can('payments.manage')" v-model:open="open" title="Chi các khoản đủ điều kiện" :dirty="meta.dirty && !notice">
        <template #trigger><Button type="button">Tạo thanh toán</Button></template>
        <form class="grid gap-3" @submit="submit">
          <Field label="Publisher" :error="errors.publisher_id">
            <Combobox v-if="publishers.options.value.length" v-model="publisherId" :options="publishers.options.value" placeholder="Tìm Publisher" />
            <Input v-else v-model="publisherId" v-bind="publisherAttrs" />
          </Field>
          <Field label="Mã Idempotency-Key" :error="errors.idempotency_key"><Input v-model="key" v-bind="keyAttrs" /></Field>
          <Alert v-if="notice" tone="success" :title="notice" />
          <Alert v-if="formError" tone="danger" :title="formError" />
          <Button v-if="!notice" type="submit" :disabled="isSubmitting">Tạo thanh toán</Button>
          <Button v-else type="button" @click="finish">Xong</Button>
        </form>
      </FormDialog>
    </template>
  </RecordPage>
</template>
