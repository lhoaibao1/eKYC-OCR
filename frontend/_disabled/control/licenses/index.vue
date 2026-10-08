<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { licenseSchema } from "~/schemas/affiliate"
import { api } from "~/lib/api/client"
import { formatDay } from "~/lib/format/date"
import { errorMessage } from "~/lib/feedback"
import { statusBadge } from "~/lib/affiliate/present"
import { licenseStatuses } from "~/lib/options"
import { planLabel } from "~/lib/copy"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "control", middleware: ["platform"] })
type Tenant = { id: string; name: string; slug: string; license?: { effective_status?: string; plan_code?: string; expires_at?: string | null } }
const open = ref(false)
const formError = ref("")
const tenants = useQuery({
  queryKey: ["control-tenants"],
  queryFn: () => api<{ data: Tenant[] }>("/api/v1/control/tenants"),
})
const rows = computed(() =>
  (tenants.data.value?.data ?? []).map((row) => ({
    name: row.name,
    slug: row.slug,
    plan: planLabel(row.license?.plan_code || ""),
    status: row.license?.effective_status ?? "",
    expires: formatDay(row.license?.expires_at),
  })),
)
const tenantOptions = computed(() => (tenants.data.value?.data ?? []).map((row) => ({ value: row.id, label: row.name })))
const columns = [
  { accessorKey: "name", header: "Doanh nghiệp" },
  { accessorKey: "slug", header: "Mã đường dẫn" },
  { accessorKey: "plan", header: "Gói" },
  { accessorKey: "status", header: "Hiệu lực", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "expires", header: "Hết hạn" },
]
const { handleSubmit, errors, defineField, isSubmitting, meta, resetForm } = useForm({
  validationSchema: toTypedSchema(licenseSchema),
  initialValues: { status: "ACTIVE" as const },
})
const [tenantId, tenantAttrs] = defineField("tenant_id")
const [planCode, planAttrs] = defineField("plan_code")
const [status] = defineField("status")
const submit = handleSubmit(async (values) => {
  formError.value = ""
  try {
    await api("/api/v1/control/licenses", { method: "POST", body: values })
    await tenants.refetch()
    toast({ tone: "success", title: "Đã cấp giấy phép" })
    resetForm()
    open.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không cấp được giấy phép")
    toast({ tone: "error", title: formError.value })
  }
})
</script>
<template>
  <div class="grid gap-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <PageHeader eyebrow="Điều hành" title="Giấy phép" />
      <FormDialog v-model:open="open" title="Cấp giấy phép" :dirty="meta.dirty">
        <template #trigger><Button type="button">Cấp</Button></template>
        <form class="grid gap-3" @submit="submit">
          <Field label="Doanh nghiệp" :error="errors.tenant_id">
            <Combobox v-if="tenantOptions.length" v-model="tenantId" :options="tenantOptions" placeholder="Tìm doanh nghiệp" />
            <Input v-else v-model="tenantId" v-bind="tenantAttrs" />
          </Field>
          <Field label="Mã gói" :error="errors.plan_code"><Input v-model="planCode" v-bind="planAttrs" /></Field>
          <Field label="Trạng thái" :error="errors.status"><Select v-model="status" :options="licenseStatuses" /></Field>
          <Alert v-if="formError" tone="danger" :title="formError" />
          <Button type="submit" :disabled="isSubmitting">Cấp</Button>
        </form>
      </FormDialog>
    </div>
    <DataTable :rows="rows as unknown as Record<string, unknown>[]" :columns="columns" :loading="tenants.isPending.value" :error="tenants.isError.value ? 'License list failed.' : ''" />
  </div>
</template>
