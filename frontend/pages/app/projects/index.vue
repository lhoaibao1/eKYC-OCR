<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { projectSchema } from "~/schemas/affiliate"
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
const { options } = useRecordOptions("/api/v1/advertisers", open)
const columns = [
  { accessorKey: "name", header: "Dự án", cell: (info: { getValue: () => unknown; row: { original: Record<string, unknown> } }) => h(NuxtLink, { to: `/app/projects/${info.row.original.id}`, class: "font-medium text-accent" }, () => String(info.getValue() ?? "")) },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "advertiser_id", header: "Nhà quảng cáo" },
]
const { handleSubmit, errors, defineField, isSubmitting, meta, resetForm } = useForm({ validationSchema: toTypedSchema(projectSchema) })
const [advertiserId, advertiserAttrs] = defineField("advertiser_id")
const [name, nameAttrs] = defineField("name")
const submit = handleSubmit(async (values) => {
  formError.value = ""
  try {
    await api("/api/v1/projects", { method: "POST", body: values })
    await client.invalidateQueries({ queryKey: ["/api/v1/projects"] })
    toast({ tone: "success", title: "Đã tạo dự án" })
    resetForm()
    open.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được dự án")
    toast({ tone: "error", title: formError.value })
  }
})
</script>
<template>
  <RecordPage title="Dự án" module="projects" path="/api/v1/projects" :columns="columns" description="Dự án nằm giữa nhà quảng cáo và các chiến dịch mà Publisher chạy." search advertisers>
    <template #actions>
      <FormDialog v-if="can('projects.manage')" v-model:open="open" title="Dự án mới" :dirty="meta.dirty">
        <template #trigger><Button type="button">Tạo</Button></template>
        <form class="grid gap-3" @submit="submit">
          <Field v-if="options.length" label="Nhà quảng cáo" :error="errors.advertiser_id">
            <Combobox v-model="advertiserId" :options="options" placeholder="Tìm nhà quảng cáo" />
          </Field>
          <Field v-else label="Mã nhà quảng cáo" :error="errors.advertiser_id">
            <Input v-model="advertiserId" v-bind="advertiserAttrs" />
          </Field>
          <Field label="Tên" :error="errors.name"><Input v-model="name" v-bind="nameAttrs" /></Field>
          <Alert v-if="formError" tone="danger" :title="formError" />
          <Button type="submit" :disabled="isSubmitting">Tạo</Button>
        </form>
      </FormDialog>
    </template>
  </RecordPage>
</template>
