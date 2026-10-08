<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { adjustmentSchema } from "~/schemas/affiliate"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatStamp } from "~/lib/format/date"
import { formatMinor } from "~/lib/format/money"
import { statusBadge } from "~/lib/affiliate/present"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const { can } = useAccess()
const tab = ref("earnings")
const open = ref(false)
const formError = ref("")
const publishers = useRecordOptions("/api/v1/publishers", open)
const earnings = useQuery({
  queryKey: ["/api/v1/finance/earnings"],
  queryFn: async () => {
    const res = await api<{ data: Record<string, unknown>[] }>("/api/v1/finance/earnings")
    return res.data.map((row) => ({ ...row, created_at: formatStamp(row.created_at) }))
  },
})
const ledger = useQuery({
  queryKey: ["/api/v1/finance/ledger"],
  queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/finance/ledger"),
})
const earnColumns = [
  { accessorKey: "publisher_id", header: "Publisher" },
  { accessorKey: "amount", header: "Số tiền", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "created_at", header: "Tạo lúc" },
]
const ledgerColumns = [
  { accessorKey: "kind", header: "Loại", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "publisher_amount", header: "Tiền Publisher", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
  { accessorKey: "advertiser_amount", header: "Tiền Advertiser", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
  { accessorKey: "network_amount", header: "Tiền mạng", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
]
const { handleSubmit, errors, defineField, isSubmitting, meta, resetForm } = useForm({ validationSchema: toTypedSchema(adjustmentSchema) })
const [publisherId, publisherAttrs] = defineField("publisher_id")
const [amount, amountAttrs] = defineField("amount")
const [reason, reasonAttrs] = defineField("reason")
// The duplicate guard (Idempotency key) is made here, one per opening of the form — nobody types it (owner,
// 2026-10-07); a double click on "Ghi" still records the adjustment once.
const autoKey = ref(crypto.randomUUID())
watch(open, (v) => { if (v) autoKey.value = crypto.randomUUID() })
const submit = handleSubmit(async (values) => {
  formError.value = ""
  try {
    await api("/api/v1/finance/adjustments", { method: "POST", body: { ...values, idempotency_key: autoKey.value } })
    await client.invalidateQueries({ queryKey: ["/api/v1/finance/ledger"] })
    toast({ tone: "success", title: "Đã ghi điều chỉnh" })
    resetForm()
    open.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không ghi được điều chỉnh")
    toast({ tone: "error", title: formError.value })
  }
})
</script>
<template>
  <div class="grid gap-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <PageHeader eyebrow="Tài chính" title="Hoa hồng và sổ" description="Chuyển đổi đã duyệt đóng băng một ảnh chụp hoa hồng và thêm một khoản ghi nhận. Sửa quy tắc sau đó không viết lại khoản cũ. Thu hồi và điều chỉnh là dòng sổ mới." />
      <FormDialog v-if="can('finance.manage')" v-model:open="open" title="Điều chỉnh" :dirty="meta.dirty">
        <template #trigger><Button type="button">Ghi điều chỉnh</Button></template>
        <form class="grid gap-3" @submit="submit">
          <Field label="Publisher" :error="errors.publisher_id">
            <Combobox v-if="publishers.options.value.length" v-model="publisherId" :options="publishers.options.value" placeholder="Tìm Publisher" />
            <Input v-else v-model="publisherId" v-bind="publisherAttrs" />
          </Field>
          <Field label="Số tiền (đồng)" :error="errors.amount"><Input v-model="amount" v-bind="amountAttrs" inputmode="numeric" /></Field>
          <Field label="Lý do" :error="errors.reason"><Textarea v-model="reason" v-bind="reasonAttrs" /></Field>
          <Alert v-if="formError" tone="danger" :title="formError" />
          <Button type="submit" :disabled="isSubmitting">Ghi điều chỉnh</Button>
        </form>
      </FormDialog>
    </div>
    <Tabs v-model="tab">
      <TabsList>
        <TabsTrigger value="earnings">Hoa hồng</TabsTrigger>
        <TabsTrigger value="ledger">Sổ hoa hồng</TabsTrigger>
      </TabsList>
      <TabsContent value="earnings" class="mt-4">
        <DataTable table-key="finance.earnings" export-name="Thu nhập" :rows="(earnings.data.value ?? []) as Record<string, unknown>[]" :columns="earnColumns" :loading="earnings.isPending.value" :error="earnings.isError.value ? 'Không tải được hoa hồng.' : ''" />
      </TabsContent>
      <TabsContent value="ledger" class="mt-4">
        <DataTable table-key="finance.ledger" export-name="Sổ cái" :rows="ledger.data.value?.data ?? []" :columns="ledgerColumns" :loading="ledger.isPending.value" :error="ledger.isError.value ? 'Không tải được sổ hoa hồng.' : ''" />
      </TabsContent>
    </Tabs>
  </div>
</template>
