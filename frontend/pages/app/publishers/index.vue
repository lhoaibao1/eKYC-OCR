<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { publisherSchema, publisherStatusSchema } from "~/schemas/affiliate"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { publisherStatuses } from "~/lib/options"
import { h } from "vue"
import { NuxtLink } from "#components"
import { toast } from "~/stores/toast"
import { statusBadge } from "~/lib/affiliate/present"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const { can } = useAccess()
const createOpen = ref(false)
const statusOpen = ref(false)
const formError = ref("")
const statusError = ref("")
const columns = [
  { accessorKey: "name", header: "Publisher", cell: (info: { getValue: () => unknown; row: { original: Record<string, unknown> } }) => h(NuxtLink, { to: `/app/publishers/${info.row.original.id}`, class: "font-medium text-accent" }, () => String(info.getValue() ?? "")) },
  { accessorKey: "email", header: "Email" },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "group_code", header: "Nhóm" },
]
const created = useForm({ validationSchema: toTypedSchema(publisherSchema) })
const [name, nameAttrs] = created.defineField("name")
const [email, emailAttrs] = created.defineField("email")
const [groupCode, groupAttrs] = created.defineField("group_code")
const [postbackUrl, postbackAttrs] = created.defineField("postback_url")
const create = created.handleSubmit(async (values) => {
  formError.value = ""
  try {
    await api("/api/v1/publishers", { method: "POST", body: { ...values, postback_url: values.postback_url || "" } })
    await client.invalidateQueries({ queryKey: ["/api/v1/publishers"] })
    toast({ tone: "success", title: "Đã tạo Publisher" })
    created.resetForm()
    createOpen.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được Publisher")
    toast({ tone: "error", title: formError.value })
  }
})
const statusForm = useForm({ validationSchema: toTypedSchema(publisherStatusSchema), initialValues: { status: "approved" as const, group_code: "" } })
const [id, idAttrs] = statusForm.defineField("id")
const [statusName, statusNameAttrs] = statusForm.defineField("name")
const [status, statusAttrs] = statusForm.defineField("status")
const [statusGroup, statusGroupAttrs] = statusForm.defineField("group_code")
const saveStatus = statusForm.handleSubmit(async (values) => {
  statusError.value = ""
  try {
    await api(`/api/v1/publishers/${values.id}`, { method: "PUT", body: { name: values.name, status: values.status, group_code: values.group_code || "" } })
    await client.invalidateQueries({ queryKey: ["/api/v1/publishers"] })
    toast({ tone: "success", title: "Đã lưu Publisher" })
    statusForm.resetForm()
    statusOpen.value = false
  } catch (err) {
    statusError.value = errorMessage(err, "Không cập nhật được Publisher")
    toast({ tone: "error", title: statusError.value })
  }
})
</script>
<template>
  <RecordPage title="Publisher" module="publishers" path="/api/v1/publishers" :columns="columns" description="Publisher chạy chiến dịch. Đây là đối tác affiliate, không phải nhân sự nội bộ." search :status-options="publisherStatuses">
    <template #actions>
      <FormDialog v-if="can('publishers.manage')" v-model:open="createOpen" title="Publisher mới" :dirty="created.meta.value.dirty">
        <template #trigger><Button type="button">Tạo</Button></template>
        <form class="grid gap-3" @submit="create">
          <Field label="Tên" :error="created.errors.value.name"><Input v-model="name" v-bind="nameAttrs" /></Field>
          <Field label="Email" :error="created.errors.value.email"><Input v-model="email" v-bind="emailAttrs" type="email" /></Field>
          <Field label="Nhóm" :error="created.errors.value.group_code"><Input v-model="groupCode" v-bind="groupAttrs" /></Field>
          <Field label="URL Postback" :error="created.errors.value.postback_url"><Input v-model="postbackUrl" v-bind="postbackAttrs" /></Field>
          <Alert v-if="formError" tone="danger" :title="formError" />
          <Button type="submit" :disabled="created.isSubmitting.value">Tạo</Button>
        </form>
      </FormDialog>
      <FormDialog v-if="can('publishers.manage')" v-model:open="statusOpen" title="Duyệt hoặc tắt" :dirty="statusForm.meta.value.dirty">
        <template #trigger><Button variant="outline" type="button">Lưu</Button></template>
        <form class="grid gap-3" @submit="saveStatus">
          <Field label="Mã Publisher" :error="statusForm.errors.value.id"><Input v-model="id" v-bind="idAttrs" /></Field>
          <Field label="Tên" :error="statusForm.errors.value.name"><Input v-model="statusName" v-bind="statusNameAttrs" /></Field>
          <Field label="Trạng thái" :error="statusForm.errors.value.status">
            <Select v-model="status" v-bind="statusAttrs" :options="publisherStatuses" />
          </Field>
          <Field label="Nhóm" :error="statusForm.errors.value.group_code"><Input v-model="statusGroup" v-bind="statusGroupAttrs" /></Field>
          <Alert v-if="statusError" tone="danger" :title="statusError" />
          <Button type="submit" :disabled="statusForm.isSubmitting.value">Lưu</Button>
        </form>
      </FormDialog>
    </template>
  </RecordPage>
</template>
