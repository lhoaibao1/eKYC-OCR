<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import type { ColumnDef } from "@tanstack/vue-table"
import { tenantSchema } from "~/schemas/auth"
import { ApiError } from "~/lib/api/client"
definePageMeta({ layout: "control", middleware: ["platform"] })
type TenantRow = { id: string; slug: string; name: string; status: string }
const client = useQueryClient()
const query = useQuery({
  queryKey: ["tenants"],
  queryFn: () => api<{ data: TenantRow[] }>("/api/v1/control/tenants"),
})
const columns: ColumnDef<Record<string, unknown>, unknown>[] = [
  { accessorKey: "name", header: "Name" },
  { accessorKey: "slug", header: "Slug" },
  { accessorKey: "status", header: "Status" },
]
const rows = computed(() => (query.data.value?.data ?? []) as unknown as Record<string, unknown>[])
const formError = ref("")
const { handleSubmit, errors, defineField } = useForm({
  validationSchema: toTypedSchema(tenantSchema),
  initialValues: { license_status: "TRIAL" },
})
const [name, nameAttrs] = defineField("name")
const [slug, slugAttrs] = defineField("slug")
const [ownerEmail, ownerEmailAttrs] = defineField("owner_email")
const [ownerPassword, ownerPasswordAttrs] = defineField("owner_password")
const [ownerName, ownerNameAttrs] = defineField("owner_name")
const [planCode, planCodeAttrs] = defineField("plan_code")
const [licenseStatus, licenseStatusAttrs] = defineField("license_status")
const [brandName, brandNameAttrs] = defineField("brand_name")
const submit = handleSubmit(async (values) => {
  formError.value = ""
  try {
    await api("/api/v1/control/tenants", { method: "POST", body: values })
    await client.invalidateQueries({ queryKey: ["tenants"] })
  } catch (err) {
    formError.value = err instanceof ApiError ? err.message : "Could not create tenant"
  }
})
</script>
<template>
  <div class="grid gap-6">
    <h1 class="text-2xl font-semibold">Tenants</h1>
    <p v-if="query.isPending.value">Loading</p>
    <p v-else-if="query.isError.value">The tenant list failed. No substitute rows are shown.</p>
    <DataTable v-else :rows="rows" :columns="columns" />
    <form class="grid max-w-xl gap-3 rounded-lg border border-line bg-panel p-4" @submit="submit">
      <h2 class="font-semibold">Create tenant</h2>
      <Field label="Name" :error="errors.name"><input v-model="name" v-bind="nameAttrs" class="rounded border border-line px-3 py-2" /></Field>
      <Field label="Slug" :error="errors.slug"><input v-model="slug" v-bind="slugAttrs" class="rounded border border-line px-3 py-2" /></Field>
      <Field label="Owner email" :error="errors.owner_email"><input v-model="ownerEmail" v-bind="ownerEmailAttrs" class="rounded border border-line px-3 py-2" /></Field>
      <Field label="Owner password" :error="errors.owner_password"><input v-model="ownerPassword" v-bind="ownerPasswordAttrs" type="password" class="rounded border border-line px-3 py-2" /></Field>
      <Field label="Owner name" :error="errors.owner_name"><input v-model="ownerName" v-bind="ownerNameAttrs" class="rounded border border-line px-3 py-2" /></Field>
      <Field label="Plan code" :error="errors.plan_code"><input v-model="planCode" v-bind="planCodeAttrs" class="rounded border border-line px-3 py-2" /></Field>
      <Field label="License status" :error="errors.license_status">
        <select v-model="licenseStatus" v-bind="licenseStatusAttrs" class="rounded border border-line px-3 py-2">
          <option>TRIAL</option><option>ACTIVE</option><option>SUSPENDED</option><option>EXPIRED</option><option>CANCELLED</option>
        </select>
      </Field>
      <Field label="Brand name" :error="errors.brand_name"><input v-model="brandName" v-bind="brandNameAttrs" class="rounded border border-line px-3 py-2" /></Field>
      <p v-if="formError" class="text-sm text-warn">{{ formError }}</p>
      <Button type="submit">Create</Button>
    </form>
  </div>
</template>
