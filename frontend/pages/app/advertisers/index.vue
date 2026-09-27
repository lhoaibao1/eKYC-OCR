<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { advertiserSchema } from "~/schemas/affiliate"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { h } from "vue"
import { NuxtLink } from "#components"
import { toast } from "~/stores/toast"
import { statusBadge } from "~/lib/affiliate/present"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const { can } = useAccess()
const open = ref(false)
const formError = ref("")
const columns = [
  { accessorKey: "name", header: "Nhà quảng cáo", cell: (info: { getValue: () => unknown; row: { original: Record<string, unknown> } }) => h(NuxtLink, { to: `/app/advertisers/${info.row.original.id}`, class: "font-medium text-accent" }, () => String(info.getValue() ?? "")) },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "integration_status", header: "Kết nối", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
]
const { handleSubmit, errors, defineField, isSubmitting, meta, resetForm } = useForm({ validationSchema: toTypedSchema(advertiserSchema) })
const [name, nameAttrs] = defineField("name")
const submit = handleSubmit(async (values) => {
  formError.value = ""
  try {
    await api("/api/v1/advertisers", { method: "POST", body: { name: values.name, connection: {} } })
    await client.invalidateQueries({ queryKey: ["/api/v1/advertisers"] })
    toast({ tone: "success", title: "Đã tạo nhà quảng cáo" })
    resetForm()
    open.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được nhà quảng cáo")
    toast({ tone: "error", title: formError.value })
  }
})
</script>
<template>
  <RecordPage title="Nhà quảng cáo" module="advertisers" path="/api/v1/advertisers" :columns="columns" description="Nhà quảng cáo sở hữu chương trình. Kết nối là trạng thái tích hợp, không phải trạng thái chăm sóc khách." search>
    <template #actions>
      <FormDialog v-if="can('advertisers.manage')" v-model:open="open" title="Nhà quảng cáo mới" :dirty="meta.dirty">
        <template #trigger><Button type="button">Tạo</Button></template>
        <form class="grid gap-3" @submit="submit">
          <Field label="Tên" :error="errors.name"><Input v-model="name" v-bind="nameAttrs" /></Field>
          <Alert v-if="formError" tone="danger" :title="formError" />
          <Button type="submit" :disabled="isSubmitting">Tạo</Button>
        </form>
      </FormDialog>
    </template>
  </RecordPage>
</template>
