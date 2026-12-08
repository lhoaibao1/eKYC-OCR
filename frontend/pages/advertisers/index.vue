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
import { formatMinor } from "~/lib/format/money"
import { statusBadge } from "~/lib/affiliate/present"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const { can } = useAccess()
const { locked } = useAdminCatalog()
const open = ref(false)
const formError = ref("")
// Extra columns an admin can switch on in "Cột" (hidden until chosen).
const text = (v: unknown) => (v === undefined || v === null || v === "" ? "—" : String(v))
const vnDate = (v: unknown) => (v ? new Intl.DateTimeFormat("vi-VN", { day: "2-digit", month: "2-digit", year: "numeric" }).format(new Date(String(v))) : "—")
const authLabel: Record<string, string> = { "query:token": "?token=", "query:token_private": "?token_private=", "query:api-key": "?api-key=", "header:x-api-key": "x-api-key", "header:authorization-token": "Authorization: Token", "header:authorization-bearer": "Authorization: Bearer", unknown: "Chưa rõ" }
const opt = (id: string, header: string, accessorFn: (r: Record<string, unknown>) => unknown) => ({ id, header, accessorFn, meta: { optional: true } })
const optionalColumns = [
  opt("company_name", "Tên công ty", (r) => text(r.company_name)),
  opt("tax_code", "Mã số thuế", (r) => text(r.tax_code)),
  opt("address", "Địa chỉ", (r) => text(r.address)),
  opt("website", "Website", (r) => text(r.website)),
  opt("am_name", "Tên AM", (r) => text(r.am_name)),
  opt("am_phone", "SĐT AM", (r) => text(r.am_phone)),
  opt("am_email", "Email AM", (r) => text(r.am_email)),
  opt("am_zalo", "Zalo / Telegram AM", (r) => text(r.am_zalo)),
  opt("projects", "Số dự án", (r) => Number(r.projects) || 0),
  opt("campaigns", "Số chiến dịch", (r) => Number(r.campaigns) || 0),
  opt("api_url", "Địa chỉ API", (r) => text(r.api_url)),
  opt("api_pub_id", "Pub ID", (r) => text(r.api_pub_id)),
  opt("api_auth", "Cách gửi key", (r) => authLabel[String(r.api_auth ?? "")] ?? "—"),
  opt("api_key_tail", "API key", (r) => (r.api_key_tail ? `Đã lưu (${r.api_key_tail})` : "Chưa có")),
  opt("note", "Ghi chú", (r) => text(r.note)),
  opt("created_at", "Ngày tạo", (r) => vnDate(r.created_at)),
  opt("updated_at", "Cập nhật", (r) => vnDate(r.updated_at)),
]
const columns = [
  {
    accessorKey: "name",
    header: "Advertiser",
    cell: (info: { getValue: () => unknown; row: { original: Record<string, unknown> } }) => {
      const r = info.row.original
      return h(NuxtLink, { to: `/partner/advertisers/${r.id}`, class: "adv-name" }, () => [
        h("span", { class: "adv-logo" }, r.logo_url ? [h("img", { src: String(r.logo_url), alt: "" })] : String(info.getValue() ?? "?").slice(0, 1)),
        h("span", { class: "adv-text" }, [h("b", String(info.getValue() ?? "")), r.company_name ? h("small", String(r.company_name)) : null]),
      ])
    },
  },
  { id: "am", header: "AM phụ trách", accessorFn: (r: Record<string, unknown>) => [r.am_name, r.am_phone].filter(Boolean).join(" · ") || "—" },
  ...(can("conversions.read") ? [{ accessorKey: "orders", header: "Đơn", cell: (info: { getValue: () => unknown }) => Number(info.getValue()) || 0 }, { accessorKey: "sale_amount", header: "Doanh số ghi nhận", cell: (info: { getValue: () => unknown }) => formatMinor(info.getValue()) }] : []),
  ...optionalColumns,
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
    toast({ tone: "success", title: "Đã tạo Advertiser" })
    resetForm()
    open.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được Advertiser")
    toast({ tone: "error", title: formError.value })
  }
})
</script>
<template>
  <RecordPage title="Advertiser" module="advertisers" path="/api/v1/advertisers" :columns="columns" description="Advertiser sở hữu chương trình. Kết nối là trạng thái tích hợp, không phải trạng thái chăm sóc khách." search>
    <template #actions>
      <AdminManagedNote v-if="locked && can('advertisers.manage')" what="Advertiser" class="adv-locked" />
      <FormDialog v-else-if="can('advertisers.manage')" v-model:open="open" title="Advertiser mới" :dirty="meta.dirty">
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
<style scoped>
:deep(.adv-name) { display: inline-flex; align-items: center; gap: 10px; color: inherit; text-decoration: none; }
:deep(.adv-logo) { display: grid; place-items: center; flex: none; width: 36px; height: 36px; overflow: hidden; border: 1px solid var(--color-border-default); border-radius: 10px; font-weight: 700; color: var(--hub-accent, #6d4aff); background: var(--color-neutral-primary, #fff); }
:deep(.adv-logo img) { max-width: 30px; max-height: 30px; object-fit: contain; }
:deep(.adv-text) { display: grid; gap: 1px; }
:deep(.adv-text b) { color: var(--hub-accent, #6d4aff); font-weight: 600; }
:deep(.adv-text small) { color: var(--hub-muted, var(--color-body-subtle)); font-size: .78rem; }
</style>
