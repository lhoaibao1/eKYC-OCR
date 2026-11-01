<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { KeyRound, Lock, LockOpen, Pencil, Plus, Search, Webhook } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import type { PartnerAccount } from "~/composables/usePartnerIntegration"
import "~/assets/integration.css"

// Tích hợp API → Đối tác (admins, 2026-10-19: "quản lý đối tác ở đâu?"): every Partner account — add one (a member
// account with the role Partner, invited by mail), its contact and note, lock / unlock it, and go to its API keys
// and postbacks. Backend: partner_api.go (listPartners, createPartner, updatePartner).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const t = usePartnerTarget()
const list = computed(() => t.partners.data.value?.data ?? [])
const q = ref("")
const fold = (s: string) => s.normalize("NFD").replace(/[̀-ͯ]/g, "").replace(/đ/g, "d").toLowerCase()
const shown = computed(() => list.value.filter((p) => !q.value.trim() || fold(`${p.name} ${p.email} ${p.code} ${p.contact} ${p.phone}`).includes(fold(q.value.trim()))))
const refresh = () => client.invalidateQueries({ queryKey: ["/api/v1/integration/partners"] })

const addOpen = ref(false)
const add = reactive({ name: "", email: "", phone: "", contact: "", note: "" })
const adding = ref(false)
async function create() {
  adding.value = true
  try {
    const res = await api<{ data: { id: string; invited: boolean } }>("/api/v1/integration/partners", { method: "POST", body: { ...add } })
    toast({ tone: "success", title: res.data.invited ? `Đã tạo đối tác và gửi email mời tới ${add.email}` : "Đã tạo đối tác (chưa gửi được email mời — kiểm tra cấu hình mail)" })
    addOpen.value = false
    Object.assign(add, { name: "", email: "", phone: "", contact: "", note: "" })
    await refresh()
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tạo được đối tác") })
  } finally {
    adding.value = false
  }
}

const editOpen = ref(false)
const edit = reactive({ id: "", name: "", contact: "", note: "", status: "active" as "active" | "disabled" })
function openEdit(p: PartnerAccount) {
  Object.assign(edit, { id: p.id, name: p.name, contact: p.contact, note: p.note, status: p.status })
  editOpen.value = true
}
const saving = ref(false)
async function save(body = { contact: edit.contact, note: edit.note, status: edit.status }, id = edit.id) {
  saving.value = true
  try {
    await api(`/api/v1/integration/partners/${id}`, { method: "PUT", body })
    editOpen.value = false
    await refresh()
    toast({ tone: "success", title: "Đã lưu" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
async function toggleLock(p: PartnerAccount) {
  const lock = p.status === "active"
  if (lock && !(await askConfirm({ kind: "lock", title: `Khóa đối tác ${p.name}? API key của họ bị từ chối và HUB ngừng gửi postback cho tới khi mở lại.` }))) return
  save({ contact: p.contact, note: p.note, status: lock ? "disabled" : "active" }, p.id)
}
const go = (path: string, id: string) => ({ path, query: { partner: id } })
const pager = usePager(shown)
</script>
<template>
  <div class="itg">
    <div class="pt-top">
      <PageHeader eyebrow="Tích hợp API" title="Đối tác" description="Đối tác kéo đơn từ HUB qua API. Mỗi đối tác là một tài khoản Partner: thêm đối tác, cấp API key, map postback theo chiến dịch, khóa khi cần." />
      <Button v-if="t.asAdmin.value" type="button" @click="addOpen = true"><Plus :size="15" /> Thêm đối tác</Button>
    </div>
    <p v-if="!t.asAdmin.value" class="itg-note itg-note--bad">Trang này dành cho quản trị.</p>
    <p v-else-if="t.partners.isError.value" class="itg-note itg-note--bad">{{ errorMessage(t.partners.error.value, "Không tải được danh sách đối tác") }}</p>

    <template v-else>
      <div class="itg-kpis">
        <div class="itg-kpi"><span>Đối tác</span><b>{{ list.length }}</b></div>
        <div class="itg-kpi itg-kpi--ok"><span>Có API key</span><b>{{ list.filter((p) => p.keys).length }}</b></div>
        <div class="itg-kpi"><span>Postback</span><b>{{ list.reduce((n, p) => n + p.postbacks, 0) }}</b></div>
        <div class="itg-kpi itg-kpi--bad"><span>Postback lỗi 24h</span><b>{{ list.reduce((n, p) => n + p.failed_24h, 0) }}</b></div>
      </div>

      <section class="nova-card itg-card">
        <label class="pt-search"><Search :size="16" /><Input v-model="q" placeholder="Tìm theo tên, email, mã, người liên hệ" /></label>
        <div v-if="t.partners.data.value && !list.length" class="pt-empty">
          <b>Chưa có đối tác</b>
          <span>Thêm đối tác để cấp API key và map postback cho họ.</span>
          <Button type="button" @click="addOpen = true"><Plus :size="15" /> Thêm đối tác</Button>
        </div>
        <div v-else class="itg-table-wrap" style="margin-top: 10px">
          <table class="itg-table">
            <thead><tr><th>Đối tác</th><th>Liên hệ</th><th>API</th><th>Postback</th><th>Trạng thái</th><th /></tr></thead>
            <tbody>
              <tr v-for="p in pager.rows" :key="p.id" :class="{ 'pt-off': p.status !== 'active' }">
                <td><b>{{ p.name }}</b><small>{{ p.email }}</small></td>
                <td>{{ p.contact || "—" }}<small v-if="p.phone">{{ p.phone }}</small><small v-if="p.note" class="pt-note">{{ p.note }}</small></td>
                <td>
                  <span class="itg-badge" :class="p.keys ? 'itg-badge--ok' : 'itg-badge--idle'"><i />{{ p.keys ? "Có API key" : "Chưa có key" }}</span>
                  <small v-if="p.code">Pub ID {{ p.code }}</small><small v-if="p.last_used_at">gọi API gần nhất {{ unixStamp(p.last_used_at) }}</small>
                </td>
                <td>{{ p.postbacks }} postback<small>{{ p.sent_24h }} đã gửi / 24h<template v-if="p.failed_24h"> · <span class="pt-bad">{{ p.failed_24h }} lỗi</span></template></small></td>
                <td><span class="itg-badge" :class="p.status === 'active' ? 'itg-badge--ok' : 'itg-badge--bad'"><i />{{ p.status === "active" ? "Hoạt động" : "Đã khóa" }}</span></td>
                <td>
                  <div class="itg-actions pt-actions">
                    <NuxtLink :to="go('/integration', p.id)"><KeyRound :size="14" /> API key</NuxtLink>
                    <NuxtLink :to="go('/integration/postbacks', p.id)"><Webhook :size="14" /> Postback</NuxtLink>
                    <button type="button" class="itg-btn" title="Sửa" @click="openEdit(p)"><Pencil :size="14" /></button>
                    <button type="button" class="itg-btn" :title="p.status === 'active' ? 'Khóa' : 'Mở khóa'" :disabled="saving" @click="toggleLock(p)"><Lock v-if="p.status === 'active'" :size="14" /><LockOpen v-else :size="14" /></button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
          <ListPager :pager="pager" />
          <p v-if="list.length && !shown.length" class="itg-muted" style="padding: 10px 4px">Không có đối tác khớp.</p>
        </div>
      </section>
    </template>

    <FormDialog v-model:open="addOpen" title="Thêm đối tác" description="Tạo tài khoản Partner cho đối tác. HUB gửi email mời đặt mật khẩu; đối tác đăng nhập là thấy API key, postback và tài liệu của mình." size="lg">
      <form class="pt-form" @submit.prevent="create">
        <Field label="Tên đối tác / công ty"><Input v-model="add.name" maxlength="120" placeholder="Công ty ABC" /></Field>
        <div class="pt-two">
          <Field label="Email đăng nhập"><Input v-model="add.email" type="email" placeholder="tech@abc.vn" /></Field>
          <Field label="Số điện thoại"><Input v-model="add.phone" placeholder="0912 345 678" /></Field>
        </div>
        <Field label="Người liên hệ kỹ thuật"><Input v-model="add.contact" maxlength="120" placeholder="Anh Minh — kỹ thuật" /></Field>
        <Field label="Ghi chú"><Textarea v-model="add.note" rows="2" maxlength="500" placeholder="Hợp đồng, phạm vi chiến dịch…" /></Field>
        <div class="pt-foot"><Button type="submit" :disabled="adding || !add.name.trim() || !add.email.includes('@')">Tạo đối tác & gửi email mời</Button></div>
      </form>
    </FormDialog>

    <FormDialog v-model:open="editOpen" :title="`Sửa đối tác ${edit.name}`" description="Tên và email đổi ở Đội nhóm → Thành viên.">
      <form class="pt-form" @submit.prevent="save()">
        <Field label="Người liên hệ kỹ thuật"><Input v-model="edit.contact" maxlength="120" /></Field>
        <Field label="Ghi chú"><Textarea v-model="edit.note" rows="3" maxlength="500" /></Field>
        <div class="pt-radio">
          <label><input v-model="edit.status" type="radio" value="active" /> Hoạt động</label>
          <label><input v-model="edit.status" type="radio" value="disabled" /> Khóa (từ chối API key, ngừng postback)</label>
        </div>
        <div class="pt-foot"><Button type="submit" :disabled="saving">Lưu</Button></div>
      </form>
    </FormDialog>
  </div>
</template>
<style scoped>
.pt-top { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 12px; }
.pt-search { position: relative; display: block; max-width: 460px; color: var(--hub-muted, var(--color-body-subtle)); }
.pt-search > svg { position: absolute; left: 12px; top: 50%; transform: translateY(-50%); z-index: 1; pointer-events: none; }
html .pt-search input, html.hub-astra .pt-search input { width: 100%; height: 42px; padding-left: 36px !important; }
.pt-empty { display: grid; gap: 6px; justify-items: start; margin-top: 12px; padding: 18px; border-radius: 14px; border: 1px dashed var(--hub-line, var(--color-border-default)); }
.pt-empty span { font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pt-off td { opacity: .6; }
.pt-off td:last-child, .pt-off td:nth-child(5) { opacity: 1; }
.pt-note { max-width: 260px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pt-bad { color: #dc2626; font-weight: 700; }
.pt-actions { flex-wrap: nowrap; justify-content: flex-end; }
.pt-form { display: grid; gap: 12px; }
.pt-two { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.pt-radio { display: grid; gap: 6px; font-size: .9rem; }
.pt-radio label { display: flex; align-items: center; gap: 8px; }
.pt-foot { display: flex; justify-content: flex-end; }
@media (max-width: 767px) { .pt-two { grid-template-columns: 1fr; } }
</style>
