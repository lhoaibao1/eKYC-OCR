<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { publisherSchema } from "~/schemas/affiliate"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { publisherStatuses } from "~/lib/options"
import { h } from "vue"
import { Mail, Trash2 } from "lucide-vue-next"
import { resendMemberMail } from "~/lib/memberMail"
import type { ColumnDef } from "@tanstack/vue-table"
import { NuxtLink, UserAvatar } from "#components"
import { toast } from "~/stores/toast"
import { cellText, kycLabels, memberColumns } from "~/lib/memberColumns"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const phoneLayout = usePhone()
const client = useQueryClient()
const { can } = useAccess()
const createOpen = ref(false)
const formError = ref("")
// Every column the member list can show; the Admin picks which and their order ("Cột" above the table).
const columns = computed(() => {
  const cols: Record<string, unknown>[] = memberColumns.map((c) => ({
    id: c.key,
    accessorKey: c.key,
    header: c.label,
    cell: (info: { row: { original: Record<string, unknown> } }) => {
      const row = info.row.original
      if (c.key === "name") {
        return h("span", { class: "pub-name" }, [
          h(UserAvatar, { src: (row.avatar_url as string) || "", name: String(row.name ?? ""), size: 28 }),
          h(NuxtLink, { to: `/user_manager/members/${row.id}`, class: "font-medium text-accent" }, () => String(row.name ?? "")),
        ])
      }
      return c.cell ? c.cell(row) : cellText(row[c.key])
    },
  }))
  cols.push({
    id: "edit",
    header: "",
    cell: (info: { row: { original: Record<string, unknown> } }) =>
      can("publishers.manage")
        ? h("span", { class: "pub-acts" }, [
            h("button", { type: "button", class: "pub-edit", onClick: () => (editId.value = String(info.row.original.id)) }, "Sửa"),
            h("button", { type: "button", class: "pub-edit", title: "Gửi lại email", "aria-label": "Gửi lại email", onClick: () => resendMemberMail(String(info.row.original.id), String(info.row.original.name || info.row.original.email || "")) }, [h(Mail, { size: 14 })]),
            h("button", { type: "button", class: "pub-edit pub-edit--danger", title: "Khóa hoặc xóa thành viên", "aria-label": "Khóa hoặc xóa thành viên", onClick: () => (danger.value = info.row.original) }, [h(Trash2, { size: 14 })]),
          ])
        : null,
  })
  return cols as unknown as ColumnDef<Record<string, unknown>, unknown>[]
})

// Filters beyond search / status / join date.
const rowsQuery = useQuery({ queryKey: ["/api/v1/publishers"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/publishers") })
const extra = reactive({ role: "", kyc: "", channel: "", region: "", team: "", manager: "", am: "" })
const extraActive = computed(() => Object.values(extra).some(Boolean))
function optionsOf(field: string, all: string) {
  const seen = [...new Set((rowsQuery.data.value?.data ?? []).map((r) => String(r[field] ?? "")).filter(Boolean))].sort((a, b) => a.localeCompare(b, "vi"))
  return [{ value: "", label: all }, ...seen.map((v) => ({ value: v, label: v }))]
}
const kycOptions = [{ value: "", label: "Mọi trạng thái" }, ...Object.entries(kycLabels).map(([value, k]) => ({ value, label: k.label }))]
function extraFilter(row: Record<string, unknown>) {
  if (extra.role && row.role !== extra.role) return false
  if (extra.kyc && String(row.kyc_status ?? "none") !== extra.kyc) return false
  if (extra.channel && row.channel !== extra.channel) return false
  if (extra.region && row.region !== extra.region) return false
  if (extra.team && row.team !== extra.team) return false
  if (extra.manager && row.manager_name !== extra.manager) return false
  if (extra.am === "-" ? row.am_name : extra.am && row.am_name !== extra.am) return false
  return true
}
function clearExtra() {
  Object.assign(extra, { role: "", kyc: "", channel: "", region: "", team: "", manager: "", am: "" })
}
const created = useForm({ validationSchema: toTypedSchema(publisherSchema), initialValues: { password: "", manager_id: "", advertiser_id: "", member_code: "", address: "", group_code: "" } })
const [roleId, roleIdAttrs] = created.defineField("role_id")
const [managerId, managerIdAttrs] = created.defineField("manager_id")
const [advertiserId] = created.defineField("advertiser_id")
const [memberCode, memberCodeAttrs] = created.defineField("member_code")
const [password, passwordAttrs] = created.defineField("password")
const [groupCode] = created.defineField("group_code")

// Default the role to Publisher once the roles are known.
const roleList = useQuery({ queryKey: ["/api/v1/tenant/roles"], queryFn: () => api<{ data: { id: string; code: string }[] }>("/api/v1/tenant/roles"), enabled: createOpen })
watch(() => roleList.data.value?.data, (list) => {
  if (list && !roleId.value) roleId.value = list.find((r) => r.code === "publisher")?.id ?? ""
})
const editId = ref("")
const danger = ref<Record<string, unknown> | null>(null)
const [name, nameAttrs] = created.defineField("name")
const [email, emailAttrs] = created.defineField("email")
const [phone, phoneAttrs] = created.defineField("phone")
const [idNumber, idNumberAttrs] = created.defineField("id_number")
const [dob, dobAttrs] = created.defineField("date_of_birth")
const [issued, issuedAttrs] = created.defineField("id_issue_date")
const [issuePlace, issuePlaceAttrs] = created.defineField("id_issue_place")
const [address, addressAttrs] = created.defineField("address")
const [taxCode, taxAttrs] = created.defineField("tax_code")
const [bankName, bankNameAttrs] = created.defineField("bank_name")
const [bankNumber, bankNumberAttrs] = created.defineField("bank_account_number")
const [bankHolder, bankHolderAttrs] = created.defineField("bank_account_name")
const create = created.handleSubmit(async (values) => {
  formError.value = ""
  try {
    const res = await api<{ data: { account?: { created?: boolean; invited?: boolean; existed?: boolean } } }>("/api/v1/publishers", {
      method: "POST",
      body: { ...values, postback_url: values.postback_url || "" },
    })
    await client.invalidateQueries({ queryKey: ["/api/v1/publishers"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/members"] })
    const acc = res.data.account
    toast({
      tone: "success",
      title: "Đã tạo thành viên",
      description: acc?.existed
        ? "Email này đã có tài khoản đăng nhập, giữ nguyên vai trò cũ."
        : acc?.invited
          ? "Đã gửi thư mời đặt mật khẩu."
          : values.password
            ? "Tài khoản đăng nhập bằng mật khẩu vừa đặt."
            : "Chưa gửi được thư mời. Hãy kiểm tra Cài đặt → Email.",
    })
    created.resetForm()
    createOpen.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được thành viên")
    toast({ tone: "error", title: formError.value })
  }
})
</script>
<template>
  <MobileTeam v-if="phoneLayout" />
  <RecordPage v-else title="Thành viên" module="publishers" path="/api/v1/publishers" :columns="columns" description="Hồ sơ định danh để ký hợp đồng và trả hoa hồng." search :status-options="publisherStatuses" date-field="created_at" :extra-filter="extraFilter" :extra-active="extraActive" table-key="members" @clear-filters="clearExtra">
    <template #filters>
      <Field label="Vai trò"><Select v-model="extra.role" :options="optionsOf('role', 'Mọi vai trò')" placeholder="Mọi vai trò" /></Field>
      <Field label="Định danh"><Select v-model="extra.kyc" :options="kycOptions" placeholder="Mọi trạng thái" /></Field>
      <Field label="Kênh"><Select v-model="extra.channel" :options="optionsOf('channel', 'Mọi kênh')" placeholder="Mọi kênh" /></Field>
      <Field label="Vùng"><Select v-model="extra.region" :options="optionsOf('region', 'Mọi vùng')" placeholder="Mọi vùng" /></Field>
      <Field label="Team"><Select v-model="extra.team" :options="optionsOf('team', 'Mọi team')" placeholder="Mọi team" /></Field>
      <Field label="Quản lý trực tiếp"><Select v-model="extra.manager" :options="optionsOf('manager_name', 'Mọi người quản lý')" placeholder="Mọi người quản lý" searchable /></Field>
      <Field label="AM"><Select v-model="extra.am" :options="[...optionsOf('am_name', 'Mọi AM'), { value: '-', label: 'Chưa có AM' }]" placeholder="Mọi AM" searchable /></Field>
    </template>
    <template #actions>
      <FormDialog v-if="can('publishers.manage')" v-model:open="createOpen" title="Thêm thành viên" description="Tạo hồ sơ và tài khoản đăng nhập." size="lg" :dirty="created.meta.value.dirty">
        <template #trigger><Button type="button">Thêm thành viên</Button></template>
        <form class="pub-form hub-scroll-form" @submit="create">
          <section>
            <h3>Tài khoản</h3>
            <div class="pub-grid">
              <Field label="Họ và tên" :error="created.errors.value.name"><Input v-model="name" v-bind="nameAttrs" autocomplete="off" /></Field>
              <Field label="Số điện thoại" :error="created.errors.value.phone"><Input v-model="phone" v-bind="phoneAttrs" inputmode="tel" /></Field>
              <Field label="Email" :error="created.errors.value.email" class="pub-span"><Input v-model="email" v-bind="emailAttrs" type="email" autocomplete="off" /></Field>
              <MemberLineFields v-model:role-id="roleId" v-model:manager-id="managerId" v-model:advertiser-id="advertiserId" v-model:group-code="groupCode" :role-error="created.errors.value.role_id" :manager-error="created.errors.value.manager_id" />
              <Field v-if="can('rbac.manage')" label="Mã NV cũ (không bắt buộc)" :error="created.errors.value.member_code">
                <Input v-model="memberCode" v-bind="memberCodeAttrs" spellcheck="false" placeholder="VD: RD260147 — để trống thì hệ thống tự cấp" />
                <small v-if="memberCode" class="pub-note">Người chuyển từ hệ thống cũ: tài khoản ở trạng thái chờ định danh. Để trống mật khẩu thì hệ thống gửi thư “Tài khoản đã được khởi tạo” kèm tên đăng nhập và mật khẩu ban đầu.</small>
              </Field>
              <Field label="Mật khẩu ban đầu" :error="created.errors.value.password" class="pub-span">
                <Input v-model="password" v-bind="passwordAttrs" type="password" autocomplete="new-password" placeholder="Để trống: gửi thư mời đặt mật khẩu qua email" />
              </Field>
            </div>
          </section>
          <section>
            <h3>Định danh</h3>
            <div class="pub-grid">
              <Field label="CCCD" :error="created.errors.value.id_number"><Input v-model="idNumber" v-bind="idNumberAttrs" inputmode="numeric" maxlength="12" /></Field>
              <Field label="Ngày sinh" :error="created.errors.value.date_of_birth"><Input v-model="dob" v-bind="dobAttrs" type="date" /></Field>
              <Field label="Ngày cấp" :error="created.errors.value.id_issue_date"><Input v-model="issued" v-bind="issuedAttrs" type="date" /></Field>
              <Field label="Nơi cấp" :error="created.errors.value.id_issue_place"><IssuePlaceSelect v-model="issuePlace" v-bind="issuePlaceAttrs" /></Field>
              <Field label="Địa chỉ thường trú" :error="created.errors.value.address" class="pub-span"><AddressPicker v-model="address" v-bind="addressAttrs" /></Field>
            </div>
          </section>
          <section>
            <h3>Thanh toán</h3>
            <div class="pub-grid">
              <Field label="Ngân hàng" :error="created.errors.value.bank_name" class="pub-span"><BankSelect v-model="bankName" v-bind="bankNameAttrs" /></Field>
              <Field label="Số tài khoản" :error="created.errors.value.bank_account_number"><Input v-model="bankNumber" v-bind="bankNumberAttrs" inputmode="numeric" /></Field>
              <Field label="Chủ tài khoản" :error="created.errors.value.bank_account_name"><Input v-model="bankHolder" v-bind="bankHolderAttrs" placeholder="VIẾT HOA KHÔNG DẤU" /></Field>
              <Field label="Mã số thuế" :error="created.errors.value.tax_code"><Input v-model="taxCode" v-bind="taxAttrs" inputmode="numeric" /></Field>
            </div>
          </section>
          <Alert v-if="formError" tone="danger" :title="formError" />
          <Button type="submit" :disabled="created.isSubmitting.value">Tạo thành viên</Button>
        </form>
      </FormDialog>
    </template>
  </RecordPage>
  <MemberEditDialog v-if="editId" :id="editId" @close="editId = ''" />
  <MemberDangerDialog v-if="danger" :open="true" :id="String(danger.id)" :name="String(danger.name ?? '')" :email="String(danger.email ?? '')" :code="String(danger.rd_code ?? '')" :locked="danger.login_status === 'locked'" @update:open="(v: boolean) => !v && (danger = null)" @deleted="danger = null" @changed="danger = null" />
</template>
<style scoped>
/* One line per member: names, teams and emails no longer break into 3–4 lines; the table scrolls sideways instead. */
:deep(.nova-table td), :deep(.nova-table th) { white-space: nowrap; }
:deep(.pub-acts) { display: inline-flex; gap: 6px; }
:deep(.pub-edit--danger) { display: inline-grid; place-items: center; padding: 4px 8px; color: #dc2626; border-color: rgba(220, 38, 38, .35); }
:deep(.pub-edit--danger:hover) { background: rgba(220, 38, 38, .08); border-color: #dc2626; color: #dc2626; }
:deep(.pub-name) { display: inline-flex; align-items: center; gap: 10px; }
:deep(.pub-edit) { padding: 4px 12px; border-radius: 8px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font-size: .8rem; cursor: pointer; }
:deep(.pub-edit:hover) { border-color: var(--hub-accent, var(--color-brand)); color: var(--hub-accent, var(--color-brand)); }
.pub-form { display: grid; gap: 18px; max-height: 72vh; }
.pub-form section { display: grid; gap: 10px; }
.pub-form h3 { margin: 0; font-size: .78rem; font-weight: 700; letter-spacing: .06em; text-transform: uppercase; color: var(--hub-muted, var(--color-body-subtle)); }
.pub-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 14px; }
.pub-span { grid-column: 1 / -1; }
@media (max-width: 640px) { .pub-grid { grid-template-columns: minmax(0, 1fr); } }
</style>
