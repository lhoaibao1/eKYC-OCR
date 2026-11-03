<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { X } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Cài đặt đối soát: who makes payment orders (Kế toán), who approves them (Giám đốc) — named people, since the HUB's
// roles are fixed — and the company account printed on every UNC. Nobody named = the unit's admins, who still never
// approve their own order. Backend: payment_orders.go (finance_roles).
type Company = { name: string; tax_code: string; address: string; bank_name: string; bank_branch: string; account_number: string; account_name: string }
type Data = { roles: { makers: string[] | null; approvers: string[] | null; company: Company }; people: { id: string; name: string; email: string }[] }
const client = useQueryClient(),owner=useBiOwner()
const {can}=useAccess()
const q = useQuery({ queryKey: computed(()=>["/api/v1/tenant/finance/settings",owner.value]), queryFn: () => api<{ data: Data }>("/api/v1/tenant/finance/settings") })
const people = computed(() => q.data.value?.data.people ?? [])
const form = reactive({ makers: [] as string[], approvers: [] as string[], company: { name: "", tax_code: "", address: "", bank_name: "Techcombank", bank_branch: "", account_number: "", account_name: "" } as Company })
const busy=ref(false)
const draft=useBiDraft(()=>JSON.stringify(form),busy)
const loaded=ref(false)
function fill(d:Data){form.makers=[...(d.roles.makers||[])];form.approvers=[...(d.roles.approvers||[])];Object.assign(form.company,d.roles.company,{bank_name:d.roles.company.bank_name||'Techcombank'});draft.markClean();loaded.value=true}
watch(()=>q.data.value?.data,d=>{if(!d)return;if(!loaded.value||!draft.dirty.value)fill(d)},{immediate:true})
watch(owner,()=>{draft.markClean();loaded.value=false})
const pick = reactive({ makers: "", approvers: "" })
const nameOf = (id: string) => { const p = people.value.find((x) => x.id === id); return p ? `${p.name} · ${p.email}` : id }
function add(k: "makers" | "approvers") { if (pick[k] && !form[k].includes(pick[k])) form[k].push(pick[k]); pick[k] = "" }
async function save() {
  busy.value = true
  try {
    await api("/api/v1/tenant/finance/settings", { method: "PUT", body: form })
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/finance/settings"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/finance/orders"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/reconcile"] })
    if(q.data.value?.data)fill(q.data.value.data)
    toast({ tone: "success", title: "Đã lưu cài đặt đối soát" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
const ROLES = [
  { key: "makers" as const, title: "Kế toán — lập và trình lệnh chi", hint: "Để trống: admin của đơn vị lập." },
  { key: "approvers" as const, title: "Giám đốc — duyệt lệnh chi", hint: "Để trống: admin của đơn vị duyệt. Giám đốc duyệt được cả lệnh mình lập (ghi lại là tự duyệt)." },
]
</script>

<template>
  <div class="bi-page bi-split"><p v-if="q.isError.value" class="bi-notice is-error" role="alert">{{(q.error.value as Error).message}}</p><p v-if="draft.dirty.value" class="bi-notice is-warning">Có thay đổi cấu hình chưa lưu. Dữ liệu đang nhập được giữ khi làm mới.</p>
    <section class="v"><header class="v-h"><h4>Người lập và người duyệt chi</h4><button type="button" class="pay-btn" :disabled="busy||!draft.dirty.value||!can('settings.manage')" @click="save">Lưu cài đặt</button></header>
      <p class="bi-muted">Người được chọn cần có quyền Xem Đối soát để đăng nhập cổng. Quyền lập và duyệt lệnh chi được áp dụng riêng, không mở quyền xem tiền đối tác.</p>
      <div class="roles">
        <div v-for="r in ROLES" :key="r.key" class="role">
          <b>{{ r.title }}</b><small>{{ r.hint }}</small>
          <div class="chips">
            <span v-for="id in form[r.key]" :key="id" class="chip">{{ nameOf(id) }}<button type="button" :aria-label="`Bỏ ${nameOf(id)}`" @click="form[r.key] = form[r.key].filter((x) => x !== id)"><X :size="12" /></button></span>
            <span v-if="!form[r.key].length" class="muted">Chưa chọn ai</span>
          </div>
          <div class="frm-inline">
            <BiSelect v-model="pick[r.key]" :label="r.title" placeholder="Chọn người" :options="people.map(p=>({value:p.id,label:`${p.name} · ${p.email}`}))"/>
            <button type="button" class="ghost-btn" :disabled="!pick[r.key]" @click="add(r.key)">Thêm</button>
          </div>
        </div>
      </div>
    </section>
    <section class="v">
      <header class="v-h"><h4>Tài khoản công ty (in trên UNC)</h4></header>
      <div class="frm">
        <label class="wide">Tên đơn vị trả tiền<input v-model="form.company.name" maxlength="200" placeholder="CÔNG TY TNHH CÔNG NGHỆ 3RDVN" /></label>
        <label>Mã số thuế<input v-model="form.company.tax_code" maxlength="20" /></label>
        <label class="wide2">Địa chỉ<input v-model="form.company.address" maxlength="200" /></label>
        <label>Ngân hàng<input v-model="form.company.bank_name" maxlength="100" /></label>
        <label>Chi nhánh<input v-model="form.company.bank_branch" maxlength="100" /></label>
        <label>Số tài khoản<input v-model="form.company.account_number" maxlength="30" inputmode="numeric" /></label>
        <label class="wide">Chủ tài khoản<input v-model="form.company.account_name" maxlength="200" /></label>
      </div>
    </section>
  </div>
</template>
