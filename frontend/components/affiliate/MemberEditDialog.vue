<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { publisherStatuses } from "~/lib/options"
import { toast } from "~/stores/toast"

// Edit a member: profile, status, and their login's role and place in the sales line.
const props = defineProps<{ id: string }>()
const emit = defineEmits<{ close: [] }>()
const client = useQueryClient()
const open = ref(true)
watch(open, (v) => {
  if (!v) emit("close")
})

type Account = { member_id: string; role_id: string; role_code: string; manager_id: string; leads?: { id: string }[]; advertiser_id?: string } | null
type Row = Record<string, string> & { account?: Account }
const query = useQuery({ queryKey: computed(() => [`/api/v1/publishers/${props.id}`]), queryFn: () => api<{ data: Row }>(`/api/v1/publishers/${props.id}`) })

const form = reactive({
  name: "", email: "", status: "pending", group_code: "", postback_url: "",
  phone: "", id_number: "", date_of_birth: "", id_issue_date: "", id_issue_place: "", address: "",
  tax_code: "", bank_name: "", bank_account_number: "", bank_account_name: "",
  role_id: "", manager_id: "", advertiser_id: "",
})
const leads = ref<string[]>([]) // ids of the groups this member heads (HOD, AM, TeamLead)
const account = ref<Account>(null)
const initialEmail = ref("")
const pristine = ref("")
watch(() => query.data.value?.data, (row) => {
  if (!row) return
  for (const key of Object.keys(form) as (keyof typeof form)[]) {
    if (key !== "role_id" && key !== "manager_id" && key !== "advertiser_id") form[key] = String(row[key] ?? "")
  }
  account.value = row.account ?? null
  initialEmail.value = String(row.email ?? "")
  form.role_id = row.account?.role_id ?? ""
  form.manager_id = row.account?.manager_id ?? ""
  form.advertiser_id = row.account?.advertiser_id ?? ""
  leads.value = (row.account?.leads ?? []).map((g) => g.id)
  pristine.value = JSON.stringify([form, leads.value])
}, { immediate: true })
const dirty = computed(() => pristine.value !== "" && JSON.stringify([form, leads.value]) !== pristine.value)

const saving = ref(false)
const dangerOpen = ref(false)
const error = ref("")
async function save() {
  saving.value = true
  error.value = ""
  try {
    const { role_id, manager_id, advertiser_id, ...rest } = form
    await api(`/api/v1/publishers/${props.id}`, {
      method: "PUT",
      body: { ...rest, ...(role_id ? { role_id, manager_id, advertiser_id } : {}), ...(account.value ? { leads: leads.value } : {}) },
    })
    await Promise.all([
      client.invalidateQueries({ queryKey: ["/api/v1/publishers"] }),
      client.invalidateQueries({ queryKey: [`/api/v1/publishers/${props.id}`] }),
      client.invalidateQueries({ queryKey: ["/api/v1/tenant/members"] }),
      client.invalidateQueries({ queryKey: ["/api/v1/tenant/groups"] }),
      client.invalidateQueries({ queryKey: [`/api/v1/publishers/${props.id}/profile`] }),
    ])
    toast({ tone: "success", title: account.value ? "Đã lưu thành viên" : "Đã lưu và tạo tài khoản đăng nhập", description: account.value ? undefined : "Đã gửi thư mời đặt mật khẩu." })
    open.value = false
  } catch (err) {
    error.value = errorMessage(err, "Không lưu được")
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <FormDialog v-model:open="open" title="Sửa thành viên" :description="form.email" size="lg" :dirty="dirty">
    <LoadingState v-if="query.isPending.value" />
    <form v-else class="pub-form hub-scroll-form" @submit.prevent="save">
      <section>
        <h3>Tài khoản</h3>
        <div class="pub-grid">
          <Field label="Họ và tên"><Input v-model="form.name" /></Field>
          <Field label="Email đăng nhập"><Input v-model="form.email" type="email" autocomplete="off" /></Field>
          <Field label="Số điện thoại"><Input v-model="form.phone" inputmode="tel" /></Field>
          <Field label="Trạng thái"><Select v-model="form.status" :options="publisherStatuses" /></Field>
          <MemberLineFields v-model:role-id="form.role_id" v-model:manager-id="form.manager_id" v-model:advertiser-id="form.advertiser_id" v-model:group-code="form.group_code" v-model:leads="leads" :exclude-member="account?.member_id" />
          <p v-if="account && form.email !== initialEmail" class="pub-note pub-span">Đổi email sẽ đổi luôn email đăng nhập của người này. Họ đăng nhập bằng email mới, mật khẩu giữ nguyên.</p>
          <p v-if="!account" class="pub-note pub-span">Thành viên này chưa có tài khoản đăng nhập. Chọn vai trò rồi lưu để tạo tài khoản và gửi thư mời đặt mật khẩu.</p>
        </div>
      </section>
      <section>
        <h3>Định danh</h3>
        <div class="pub-grid">
          <Field label="CCCD"><Input v-model="form.id_number" inputmode="numeric" maxlength="12" /></Field>
          <Field label="Ngày sinh"><Input v-model="form.date_of_birth" type="date" /></Field>
          <Field label="Ngày cấp"><Input v-model="form.id_issue_date" type="date" /></Field>
          <Field label="Nơi cấp"><IssuePlaceSelect v-model="form.id_issue_place" /></Field>
          <Field label="Địa chỉ thường trú" class="pub-span"><AddressPicker v-model="form.address" /></Field>
        </div>
      </section>
      <section>
        <h3>Thanh toán</h3>
        <div class="pub-grid">
          <Field label="Ngân hàng" class="pub-span"><BankSelect v-model="form.bank_name" /></Field>
          <Field label="Số tài khoản"><Input v-model="form.bank_account_number" inputmode="numeric" /></Field>
          <Field label="Chủ tài khoản"><Input v-model="form.bank_account_name" placeholder="VIẾT HOA KHÔNG DẤU" /></Field>
          <Field label="Mã số thuế"><Input v-model="form.tax_code" inputmode="numeric" /></Field>
        </div>
      </section>
      <Alert v-if="error" tone="danger" :title="error" />
      <div class="pub-foot">
        <Button type="submit" :disabled="saving || !dirty">{{ saving ? "Đang lưu…" : "Lưu thay đổi" }}</Button>
        <button type="button" class="pub-remove" @click="dangerOpen = true"><Trash2 :size="15" /> Khóa / xóa thành viên</button>
      </div>
    </form>
  </FormDialog>
  <MemberDangerDialog v-model:open="dangerOpen" :id="id" :name="form.name" :email="initialEmail || form.email" :code="query.data.value?.data?.rd_code" @deleted="open = false" @changed="open = false" />
</template>
<style scoped>
.pub-foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; }
.pub-remove { display: inline-flex; align-items: center; gap: 6px; padding: 8px 12px; border: 0; border-radius: 10px; background: transparent; color: #dc2626; font: inherit; font-size: .88rem; cursor: pointer; }
.pub-remove:hover { background: rgba(220, 38, 38, .08); }
.pub-form { display: grid; gap: 18px; max-height: 72vh; }
.pub-form section { display: grid; gap: 10px; }
.pub-form h3 { margin: 0; font-size: .78rem; font-weight: 700; letter-spacing: .06em; text-transform: uppercase; color: var(--hub-muted, var(--color-body-subtle)); }
.pub-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 14px; }
.pub-span { grid-column: 1 / -1; }
.pub-note { margin: 0; padding: 10px 12px; border-radius: 10px; font-size: .84rem; background: rgba(245, 158, 11, .1); color: #b45309; }
@media (max-width: 640px) { .pub-grid { grid-template-columns: minmax(0, 1fr); } }
</style>
