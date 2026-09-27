<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import type { ColumnDef } from "@tanstack/vue-table"
import { tenantSchema } from "~/schemas/auth"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"
import { statusBadge, statusLabel } from "~/lib/affiliate/present"
import { licenseStatuses } from "~/lib/options"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "control", middleware: ["platform"] })
type TenantRow = { id: string; slug: string; name: string; status: string }
const client = useQueryClient()
const open = ref(false)
const query = useQuery({
  queryKey: ["tenants"],
  queryFn: () => api<{ data: TenantRow[] }>("/api/v1/control/tenants"),
})
const columns: ColumnDef<Record<string, unknown>, unknown>[] = [
  { accessorKey: "name", header: "Tên" },
  { accessorKey: "slug", header: "Mã đường dẫn" },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
]
const rows = computed(() => (query.data.value?.data ?? []) as unknown as Record<string, unknown>[])
const formError = ref("")
const { handleSubmit, errors, defineField, isSubmitting, meta, resetForm } = useForm({
  validationSchema: toTypedSchema(tenantSchema),
  initialValues: { license_status: "TRIAL" as const },
})
const [name, nameAttrs] = defineField("name")
const [slug, slugAttrs] = defineField("slug")
const [ownerEmail, ownerEmailAttrs] = defineField("owner_email")
const [ownerPassword, ownerPasswordAttrs] = defineField("owner_password")
const [ownerName, ownerNameAttrs] = defineField("owner_name")
const [planCode, planCodeAttrs] = defineField("plan_code")
const [licenseStatus] = defineField("license_status")
const [brandName, brandNameAttrs] = defineField("brand_name")
const submit = handleSubmit(async (values) => {
  formError.value = ""
  try {
    await api("/api/v1/control/tenants", { method: "POST", body: values })
    await client.invalidateQueries({ queryKey: ["tenants"] })
    toast({ tone: "success", title: "Đã tạo doanh nghiệp" })
    resetForm()
    open.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được doanh nghiệp")
    toast({ tone: "error", title: formError.value })
  }
})
const failed = computed(() => (query.error.value instanceof ApiError ? localizeMessage(query.error.value.message) : query.isError.value ? "Không tải được danh sách doanh nghiệp. Không hiển thị dòng thay thế." : ""))
const statusId = ref("")
const statusBusy = ref(false)
async function setStatus(status: "active" | "suspended") {
  if (!statusId.value) return
  statusBusy.value = true
  try {
    await api(`/api/v1/control/tenants/${statusId.value}/status`, { method: "POST", body: { status } })
    await client.invalidateQueries({ queryKey: ["tenants"] })
    toast({ tone: "success", title: status === "suspended" ? "Đã tạm ngưng doanh nghiệp" : "Đã kích hoạt doanh nghiệp" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đổi được trạng thái doanh nghiệp") })
  } finally {
    statusBusy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <PageHeader eyebrow="Điều hành" title="Doanh nghiệp" description="Tạo doanh nghiệp, chủ sở hữu, gói và giấy phép trong một bước. Thương hiệu và tên miền làm ở màn riêng. Mã doanh nghiệp do máy chủ chọn." />
      <FormDialog v-model:open="open" title="Tạo doanh nghiệp" :dirty="meta.dirty" size="lg">
        <template #trigger><Button type="button">Tạo</Button></template>
        <form class="grid gap-3 sm:grid-cols-2" @submit="submit">
          <Field label="Tên" :error="errors.name"><Input v-model="name" v-bind="nameAttrs" /></Field>
          <Field label="Mã đường dẫn" :error="errors.slug"><Input v-model="slug" v-bind="slugAttrs" /></Field>
          <Field label="Email chủ sở hữu" :error="errors.owner_email"><Input v-model="ownerEmail" v-bind="ownerEmailAttrs" type="email" /></Field>
          <Field label="Mật khẩu chủ sở hữu" :error="errors.owner_password"><Input v-model="ownerPassword" v-bind="ownerPasswordAttrs" type="password" /></Field>
          <Field label="Tên chủ sở hữu" :error="errors.owner_name"><Input v-model="ownerName" v-bind="ownerNameAttrs" /></Field>
          <Field label="Mã gói" :error="errors.plan_code"><Input v-model="planCode" v-bind="planCodeAttrs" /></Field>
          <Field label="Trạng thái giấy phép" :error="errors.license_status"><Select v-model="licenseStatus" :options="licenseStatuses" /></Field>
          <Field label="Tên thương hiệu" :error="errors.brand_name"><Input v-model="brandName" v-bind="brandNameAttrs" /></Field>
          <Alert v-if="formError" class="sm:col-span-2" tone="danger" :title="formError" />
          <Button type="submit" :disabled="isSubmitting">Tạo</Button>
        </form>
      </FormDialog>
    </div>
    <form class="grid gap-3 rounded-lg border border-border bg-surface p-4 shadow-xs sm:grid-cols-[1fr_auto_auto]" @submit.prevent>
      <Field label="Đổi trạng thái">
        <Select v-model="statusId" :options="(query.data.value?.data ?? []).map((row) => ({ value: row.id, label: `${row.name} · ${statusLabel(row.status)}` }))" placeholder="Doanh nghiệp" />
      </Field>
      <div class="flex items-end"><Button type="button" variant="secondary" :disabled="statusBusy" @click="setStatus('active')">Kích hoạt</Button></div>
      <div class="flex items-end"><Button type="button" variant="destructive" :disabled="statusBusy" @click="setStatus('suspended')">Tạm ngưng</Button></div>
    </form>
    <DataTable :rows="rows" :columns="columns" :loading="query.isPending.value" :error="failed" />
  </div>
</template>
