<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { MapPinned, Network, Pencil, Plus, Trash2, Users } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Kênh (run by a HOD) → Vùng (run by an AM) → Team (run by a TeamLead). Groups carry the sales line: a region's
// AM reports to the channel's HOD, a team's TeamLead to the region's AM, a team's members to its TeamLead.
// Admin / Sale Admin manage everything; a HOD manages the regions and teams in their channel.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Kind = "channel" | "region" | "team"
type Group = { id: string; code: string; name: string; kind: Kind; manager_id: string; parent_id: string; manager_name?: string; members: number }
type RoleRow = { id: string; code: string; name: string }
type MemberRow = { id: string; email: string; display_name: string; roles?: string[] }
const kinds: Record<Kind, { label: string; head: string; role: string; parent: Kind | ""; child: Kind | ""; example: string }> = {
  channel: { label: "Kênh", head: "HOD", role: "hod", parent: "", child: "region", example: "Ví dụ: Kênh Miền Bắc" },
  region: { label: "Vùng", head: "AM", role: "am", parent: "channel", child: "team", example: "Ví dụ: Vùng Hà Nội" },
  team: { label: "Team", head: "TeamLead", role: "team_lead", parent: "region", child: "", example: "Ví dụ: Team Hà Nội 1" },
}
const { can } = useAccess()
const manage = computed(() => can("publishers.manage") || can("members.manage"))
const client = useQueryClient()
const key = ["/api/v1/tenant/groups"]
const groups = useQuery({ queryKey: key, queryFn: () => api<{ data: Group[] }>("/api/v1/tenant/groups") })
const roles = useQuery({ queryKey: ["/api/v1/tenant/roles"], queryFn: () => api<{ data: RoleRow[] }>("/api/v1/tenant/roles") })
const members = useQuery({ queryKey: ["/api/v1/tenant/members"], queryFn: () => api<{ data: MemberRow[] }>("/api/v1/tenant/members") })

const list = computed(() => groups.data.value?.data ?? [])
const byKind = (kind: Kind) => list.value.filter((g) => g.kind === kind)
const childrenOf = (g: Group) => list.value.filter((x) => x.parent_id === g.id)
// Groups whose parent is missing (made before, or their parent is outside what this person sees).
const loose = computed(() => list.value.filter((g) => g.kind !== "channel" && !list.value.some((p) => p.id === g.parent_id)))
const peopleWith = (code: string) => {
  const ids = new Set((roles.data.value?.data ?? []).filter((r) => r.code === code).map((r) => r.id))
  return (members.data.value?.data ?? []).filter((m) => (m.roles ?? []).some((id) => ids.has(id))).map((m) => ({ value: m.id, label: m.display_name || m.email, hint: m.email }))
}

// Create / edit dialog
const open = ref(false)
const form = reactive({ id: "", kind: "team" as Kind, name: "", code: "", manager_id: "", parent_id: "" })
const saving = ref(false)
const error = ref("")
function startNew(kind: Kind, parent = "") {
  Object.assign(form, { id: "", kind, name: "", code: "", manager_id: "", parent_id: parent })
  error.value = ""
  open.value = true
}
function edit(g: Group) {
  Object.assign(form, { id: g.id, kind: g.kind, name: g.name, code: g.code, manager_id: g.manager_id, parent_id: g.parent_id })
  error.value = ""
  open.value = true
}
const meta = computed(() => kinds[form.kind])
const managerOptions = computed(() => peopleWith(meta.value.role))
const parentOptions = computed(() => {
  const parent = meta.value.parent
  if (!parent) return []
  return [{ value: "", label: `Chưa thuộc ${kinds[parent].label.toLowerCase()} nào` }, ...byKind(parent).map((p) => ({ value: p.id, label: p.name, hint: p.manager_name ? `${kinds[parent].head}: ${p.manager_name}` : "" }))]
})
async function save() {
  saving.value = true
  error.value = ""
  try {
    const body = { name: form.name, code: form.code, kind: form.kind, manager_id: form.manager_id, parent_id: meta.value.parent ? form.parent_id : "" }
    const res = await api<{ data: Group[] }>(form.id ? `/api/v1/tenant/groups/${form.id}` : "/api/v1/tenant/groups", { method: form.id ? "PUT" : "POST", body })
    client.setQueryData(key, res)
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/members"] })
    toast({ tone: "success", title: form.id ? "Đã lưu" : `Đã tạo ${meta.value.label.toLowerCase()}` })
    open.value = false
  } catch (err) {
    error.value = errorMessage(err, "Không lưu được")
  } finally {
    saving.value = false
  }
}
async function remove(g: Group) {
  if (!window.confirm(`Xóa ${kinds[g.kind].label.toLowerCase()} "${g.name}"?`)) return
  try {
    const res = await api<{ data: Group[] }>(`/api/v1/tenant/groups/${g.id}`, { method: "DELETE" })
    client.setQueryData(key, res)
    toast({ tone: "success", title: "Đã xóa" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  }
}
const iconOf = (k: Kind) => (k === "channel" ? Network : k === "region" ? MapPinned : Users)
const line = (g: Group) => `${kinds[g.kind].head}: ${g.manager_name || "chưa có"}${g.kind === "team" ? ` · ${g.members} thành viên` : ""}`
</script>
<template>
  <div class="gp">
    <div class="gp-top">
      <div>
        <h1>Kênh · Vùng · Team</h1>
        <p><b>Kênh</b> do <b>HOD</b> quản lý, <b>Vùng</b> do <b>AM</b> quản lý và nằm trong một kênh, <b>Team</b> do <b>TeamLead</b> quản lý và nằm trong một vùng. Xếp người vào team là họ tự nằm dưới TeamLead, AM và HOD tương ứng.</p>
      </div>
      <div v-if="manage" class="gp-actions">
        <Button type="button" variant="outline" @click="startNew('channel')"><Network :size="15" /> Tạo kênh</Button>
        <Button type="button" variant="outline" @click="startNew('region')"><MapPinned :size="15" /> Tạo vùng</Button>
        <Button type="button" @click="startNew('team')"><Plus :size="15" /> Tạo team</Button>
      </div>
    </div>

    <LoadingState v-if="groups.isPending.value" />
    <ErrorState v-else-if="groups.isError.value" title="Không tải được" :body="errorMessage(groups.error.value, 'Thử tải lại trang.')" />
    <div v-else-if="!list.length" class="nova-card gp-empty">
      <Network :size="30" />
      <p>Chưa có kênh, vùng hay team nào. Tạo <b>kênh</b> cho HOD trước, rồi <b>vùng</b> cho AM trong kênh, rồi <b>team</b> cho TeamLead trong vùng.</p>
    </div>
    <template v-else>
      <section v-for="c in byKind('channel')" :key="c.id" class="nova-card gp-channel">
        <GroupNode :group="c" :kinds="kinds" :children-of="childrenOf" :icon-of="iconOf" :line="line" :manage="manage" @add="(k, p) => startNew(k, p)" @edit="edit" @remove="remove" />
      </section>
      <section v-if="loose.length" class="nova-card gp-channel">
        <header class="gp-head"><div class="gp-title"><strong>Chưa gắn vào cấp trên</strong><small>Gán vùng vào một kênh, team vào một vùng để người quản lý nằm đúng tuyến.</small></div></header>
        <GroupNode v-for="g in loose" :key="g.id" :group="g" :kinds="kinds" :children-of="childrenOf" :icon-of="iconOf" :line="line" :manage="manage" @add="(k, p) => startNew(k, p)" @edit="edit" @remove="remove" />
      </section>
    </template>

    <FormDialog v-model:open="open" :title="form.id ? `Sửa ${meta.label.toLowerCase()}` : `Tạo ${meta.label.toLowerCase()}`">
      <form class="gp-form" @submit.prevent="save">
        <Field label="Tên"><Input v-model="form.name" maxlength="80" :placeholder="meta.example" /></Field>
        <Field label="Mã (để trống sẽ tự tạo từ tên)"><Input v-model="form.code" maxlength="24" /></Field>
        <Field :label="`${meta.head} quản lý ${meta.label.toLowerCase()}`">
          <Select v-model="form.manager_id" :options="managerOptions" searchable :placeholder="managerOptions.length ? 'Chọn người' : `Chưa có ${meta.head} nào`" />
        </Field>
        <Field v-if="meta.parent" :label="`Thuộc ${kinds[meta.parent].label.toLowerCase()}`"><Select v-model="form.parent_id" :options="parentOptions" :searchable="parentOptions.length > 8" /></Field>
        <p class="gp-muted">{{ meta.parent ? `${meta.head} của ${meta.label.toLowerCase()} sẽ tự nằm dưới ${kinds[meta.parent].head} của ${kinds[meta.parent].label.toLowerCase()}.` : "Các vùng trong kênh sẽ do HOD này quản lý." }}</p>
        <Alert v-if="error" tone="danger" :title="error" />
        <Button type="submit" :disabled="saving || !form.name.trim()">{{ saving ? "Đang lưu…" : "Lưu" }}</Button>
      </form>
    </FormDialog>
  </div>
</template>
<style scoped>
.gp { display: grid; gap: 16px; }
.gp-top { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 16px; }
.gp-top h1 { margin: 0; font-size: 1.6rem; font-weight: 600; }
.gp-top p { margin: 6px 0 0; max-width: 56rem; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.gp-actions { display: flex; gap: 8px; }
.gp-empty { display: grid; justify-items: center; gap: 10px; padding: 40px; text-align: center; color: var(--hub-muted, var(--color-body-subtle)); }
.gp-channel { display: grid; gap: 12px; }
.gp-head, .gp-team { display: flex; align-items: center; gap: 12px; }
.gp-teams { display: grid; gap: 6px; padding-left: 22px; border-left: 2px solid color-mix(in srgb, var(--hub-accent, #6d4aff) 18%, transparent); margin-left: 17px; }
.gp-team { padding: 8px 10px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.gp-icon { flex: none; display: grid; place-items: center; width: 34px; height: 34px; border-radius: 10px; color: #0d9488; background: rgba(13, 148, 136, .1); }
.gp-icon--channel { color: var(--hub-accent, var(--color-brand)); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); }
.gp-title { display: grid; gap: 1px; min-width: 0; flex: 1; }
.gp-title small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .8rem; }
.gp-code { font-family: ui-monospace, monospace; font-weight: 600; }
.gp-tools { display: flex; gap: 4px; }
.gp-tools button { display: grid; place-items: center; width: 30px; height: 30px; border: 0; border-radius: 8px; background: transparent; color: var(--hub-muted, var(--color-body-subtle)); cursor: pointer; }
.gp-tools button:hover { background: color-mix(in srgb, currentColor 10%, transparent); color: inherit; }
.gp-tools .gp-danger:hover { background: rgba(220, 38, 38, .1); color: #dc2626; }
.gp-muted { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .84rem; }
.gp-form { display: grid; gap: 12px; }
</style>
