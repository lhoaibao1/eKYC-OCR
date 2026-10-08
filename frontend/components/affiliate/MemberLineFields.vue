<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { GitBranch } from "lucide-vue-next"
import { api } from "~/lib/api/client"

// Role and place in the sales line: HOD → AM → TeamLead → Publisher / DSA / TSA.
// The person picks only the direct manager one level up; the levels above follow from that manager.
const roleId = defineModel<string>("roleId", { default: "" })
const managerId = defineModel<string>("managerId", { default: "" })
const groupCode = defineModel<string>("groupCode", { default: "" })
const leads = defineModel<string[]>("leads", { default: () => [] }) // ids of the groups this member heads
// Role Advertiser (owner, 2026-10-03): the partner company (nhà Advertiser) whose projects they manage.
const advertiserId = defineModel<string>("advertiserId", { default: "" })
const props = defineProps<{ roleError?: string; managerError?: string; excludeMember?: string; advertiserError?: string }>()
const { can } = useAccess()

type RoleRow = { id: string; code: string; name: string }
type MemberRow = { id: string; email: string; display_name: string; roles?: string[]; manager?: { id: string; name: string } | null }
const roles = useQuery({ queryKey: ["/api/v1/tenant/roles"], queryFn: () => api<{ data: RoleRow[] }>("/api/v1/tenant/roles") })
const members = useQuery({ queryKey: ["/api/v1/tenant/members"], queryFn: () => api<{ data: MemberRow[] }>("/api/v1/tenant/members") })
type Group = { id: string; code: string; name: string; kind: "channel" | "region" | "team"; manager_id: string; manager_name?: string; parent_id: string }
const groups = useQuery({ queryKey: ["/api/v1/tenant/groups"], queryFn: () => api<{ data: Group[] }>("/api/v1/tenant/groups") })
const advertisers = useQuery({ queryKey: ["/api/v1/advertisers"], queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/advertisers") })
const advertiserOptions = computed(() => (advertisers.data.value?.data ?? []).map((a) => ({ value: a.id, label: a.name })))

const managerRoleFor: Record<string, string> = { publisher: "team_lead", dsa: "team_lead", tsa: "team_lead", team_lead: "am", am: "hod" }
const roleById = computed(() => new Map((roles.data.value?.data ?? []).map((r) => [r.id, r])))
const roleCode = computed(() => roleById.value.get(roleId.value)?.code ?? "")
const wanted = computed(() => managerRoleFor[roleCode.value] ?? "")
const wantedName = computed(() => (roles.data.value?.data ?? []).find((r) => r.code === wanted.value)?.name ?? "")
const byId = computed(() => new Map((members.data.value?.data ?? []).map((m) => [m.id, m])))
const codeOf = (m?: MemberRow) => (m?.roles ?? []).map((id) => roleById.value.get(id)?.code).find(Boolean) ?? ""

const roleOptions = computed(() => (roles.data.value?.data ?? []).filter((r) => r.code !== "admin" || can("rbac.manage")).map((r) => ({ value: r.id, label: r.name })))
const managerOptions = computed(() =>
  (members.data.value?.data ?? [])
    .filter((m) => m.id !== props.excludeMember && codeOf(m) === wanted.value)
    .map((m) => ({ value: m.id, label: m.display_name || m.email, hint: m.email })))

// Group for this level: Publisher / DSA / TSA sit in a team, a TeamLead in a region, an AM in a channel.
// The group decides the manager (its TeamLead, AM or HOD).
const groupKinds: Record<string, { kind: string; label: string; head: string }> = {
  team_lead: { kind: "team", label: "team", head: "TeamLead" },
  am: { kind: "region", label: "vùng", head: "AM" },
  hod: { kind: "channel", label: "kênh", head: "HOD" },
}
const groupKind = computed(() => (wanted.value === "team_lead" ? "team" : ""))

// A TeamLead, AM or HOD is given the team / region / channel they run (owner, 2026-09-30): "Team cho TeamLead".
const runs: Record<string, { kind: "team" | "region" | "channel"; label: string; head: string }> = {
  team_lead: { kind: "team", label: "Team", head: "TeamLead" },
  am: { kind: "region", label: "Vùng", head: "AM" },
  hod: { kind: "channel", label: "Kênh", head: "HOD" },
}
const run = computed(() => runs[roleCode.value])
const allGroups = computed(() => groups.data.value?.data ?? [])
const groupById = computed(() => new Map(allGroups.value.map((g) => [g.id, g])))
const headName = (g: Group) => g.manager_name && g.manager_id !== props.excludeMember ? `đang do ${g.manager_name} phụ trách` : ""
const addOptions = computed(() =>
  allGroups.value.filter((g) => g.kind === run.value?.kind && !leads.value.includes(g.id)).map((g) => ({ value: g.id, label: g.name, hint: [g.code, headName(g)].filter(Boolean).join(" · ") })))
const picked = ref("")
watch(picked, (id) => {
  if (!id) return
  leads.value = [...leads.value, id]
  picked.value = ""
})
const drop = (id: string) => (leads.value = leads.value.filter((x) => x !== id))
// Where the groups they run sit: team → region → channel, so the person sees who is above them.
const above = computed(() => {
  const out: string[] = []
  const seen = new Set<string>()
  let g = groupById.value.get(leads.value[0] ?? "")
  while (g?.parent_id && !seen.has(g.id)) {
    seen.add(g.id)
    g = groupById.value.get(g.parent_id)
    if (g) out.push(`${({ channel: "Kênh", region: "Vùng", team: "Team" } as Record<string, string>)[g.kind]} ${g.name}${g.manager_name ? ` (${g.manager_name})` : ""}`)
  }
  return out
})
const groupOptions = computed(() => {
  const list = (groups.data.value?.data ?? []).filter((g) => g.kind === groupKind.value)
  const k = groupKinds[wanted.value]
  const opts = [{ value: "", label: `Không thuộc ${k?.label ?? "nhóm"} nào` }, ...list.map((g) => ({ value: g.code, label: g.name, hint: `${g.code}${g.manager_name ? ` · ${k?.head}: ${g.manager_name}` : ""}` }))]
  if (groupCode.value && !list.some((g) => g.code === groupCode.value)) opts.push({ value: groupCode.value, label: groupCode.value, hint: "Mã cũ, chưa có trong Kênh · Vùng · Team" })
  return opts
})
const chosenGroup = computed(() => (groups.data.value?.data ?? []).find((g) => g.code === groupCode.value && g.kind === groupKind.value))
const managerFromGroup = computed(() => Boolean(chosenGroup.value?.manager_id))
watch([chosenGroup, groupKind], () => {
  if (chosenGroup.value?.manager_id) managerId.value = chosenGroup.value.manager_id
})

// Only the role Advertiser keeps an advertiser.
watch(roleCode, (code) => { if (code && code !== "advertiser") advertiserId.value = "" })

// Publisher / DSA / TSA: an AM field and a TeamLead field (owner, 2026-10-08: "khi k có TL là AM … quản lý", "sửa
// user … đéo có trường AM"). With a TeamLead the AM follows from the TeamLead; with none the AM manages them directly.
const memberLevel = computed(() => wanted.value === "team_lead")
const fits = (code: string) => code === wanted.value || (memberLevel.value && code === "am")
const peopleWith = (code: string) => (members.data.value?.data ?? []).filter((m) => m.id !== props.excludeMember && codeOf(m) === code)
const amPick = ref("")
const tlPick = ref("")
watch([managerId, () => members.data.value, roleCode], () => {
  if (!memberLevel.value || (tlPick.value || amPick.value) === managerId.value && managerId.value) return
  const m = byId.value.get(managerId.value)
  const code = codeOf(m)
  if (code === "team_lead") { tlPick.value = managerId.value; amPick.value = m?.manager?.id ?? "" }
  else if (code === "am") { tlPick.value = ""; amPick.value = managerId.value }
  else if (!managerId.value) tlPick.value = ""
}, { immediate: true })
const tlAm = computed(() => byId.value.get(tlPick.value)?.manager?.id ?? "")
watch(tlPick, (id) => { if (id) amPick.value = tlAm.value })
watch([tlPick, amPick], () => {
  if (!memberLevel.value) return
  const next = tlPick.value || amPick.value
  if (next !== managerId.value) managerId.value = next
})
const amOptions = computed(() => [{ value: "", label: "Chưa có AM" }, ...peopleWith("am").map((m) => ({ value: m.id, label: m.display_name || m.email, hint: m.email }))])
const tlOptions = computed(() => [
  { value: "", label: amPick.value ? "Không có TeamLead — AM quản lý trực tiếp" : "Không có TeamLead" },
  ...peopleWith("team_lead")
    .filter((m) => !amPick.value || !m.manager || m.manager.id === amPick.value || m.id === tlPick.value)
    .map((m) => ({ value: m.id, label: m.display_name || m.email, hint: [m.email, m.manager ? `AM: ${byId.value.get(m.manager.id)?.display_name ?? m.manager.name}` : "chưa có AM"].join(" · ") })),
])

// Changing the role clears a manager who no longer fits.
watch([roleCode, () => members.data.value], () => {
  if (!managerId.value || !members.data.value) return
  if (!wanted.value || !fits(codeOf(byId.value.get(managerId.value)))) managerId.value = ""
})

// The line above the new member, derived from the chosen manager and each person's own manager.
const chain = computed(() => {
  const out: { role: string; name: string }[] = []
  let m = byId.value.get(managerId.value)
  const seen = new Set<string>()
  while (m && !seen.has(m.id)) {
    seen.add(m.id)
    out.push({ role: roleById.value.get((m.roles ?? [])[0] ?? "")?.name ?? "", name: m.display_name || m.email })
    m = m.manager ? byId.value.get(m.manager.id) : undefined
  }
  return out.reverse() // top of the line first: HOD → AM → TeamLead
})
</script>
<template>
  <Field label="Vai trò" :error="roleError">
    <Select v-model="roleId" :options="roleOptions" placeholder="Chọn vai trò" :searchable="false" />
  </Field>
  <Field v-if="roleCode === 'advertiser'" label="Nhà Advertiser quản lý *" :error="advertiserError">
    <Select v-model="advertiserId" :options="advertiserOptions" :searchable="advertiserOptions.length > 8" placeholder="Chọn nhà Advertiser" />
    <small class="line-hint">Chỉ thấy dự án, đơn, lead, click và báo mất đơn của nhà Advertiser này. Quyền xử lý lead bật riêng ở Phân quyền.</small>
  </Field>
  <Field v-if="run && excludeMember" :label="`${run.label} phụ trách`" class="line-span">
    <div class="line-runs">
      <span v-for="id in leads" :key="id" class="line-run">
        <b>{{ groupById.get(id)?.name ?? id }}</b><small>{{ groupById.get(id)?.code }}</small>
        <button type="button" :aria-label="`Bỏ ${groupById.get(id)?.name ?? ''}`" @click="drop(id)">×</button>
      </span>
      <span v-if="!leads.length" class="line-none">Chưa phụ trách {{ run.label.toLowerCase() }} nào</span>
    </div>
    <Select v-model="picked" :options="addOptions" :searchable="addOptions.length > 8" :placeholder="`Thêm ${run.label.toLowerCase()} phụ trách…`" :disabled="!addOptions.length" />
    <small v-if="groups.data.value && !addOptions.length" class="line-hint">Không còn {{ run.label.toLowerCase() }} nào để thêm. Tạo mới ở Đối tác → Kênh · Vùng · Team.</small>
    <small v-if="above.length" class="line-hint">Thuộc: {{ above.join(" · ") }}. Quản lý trực tiếp tự theo {{ run.label === "Team" ? "Vùng" : "Kênh" }}.</small>
  </Field>
  <p v-else-if="run" class="line-hint line-span">{{ run.label }} phụ trách gán sau khi tạo: mở Sửa thành viên của người này.</p>
  <Field v-if="groupKind" :label="({ team: 'Team', region: 'Vùng', channel: 'Kênh' } as Record<string, string>)[groupKind] ?? ''">
    <Select v-model="groupCode" :options="groupOptions" :searchable="groupOptions.length > 8" />
  </Field>
  <template v-if="memberLevel">
    <Field label="AM quản lý" :error="managerError">
      <Select v-model="amPick" :options="amOptions" searchable :disabled="managerFromGroup || Boolean(tlPick)" placeholder="Chọn AM" />
      <small v-if="tlPick && tlAm" class="line-hint">Theo TeamLead {{ byId.get(tlPick)?.display_name }}. Bỏ TeamLead để chọn AM khác.</small>
      <small v-else-if="tlPick" class="line-hint">TeamLead {{ byId.get(tlPick)?.display_name }} chưa có AM: gán AM ở Sửa user của TeamLead.</small>
      <small v-else-if="amPick && !tlPick" class="line-hint">AM quản lý trực tiếp, thấy và quản lý được người này.</small>
    </Field>
    <Field label="TeamLead (nếu có)">
      <Select v-model="tlPick" :options="tlOptions" searchable :disabled="managerFromGroup" placeholder="Không có TeamLead" />
      <small v-if="managerFromGroup" class="line-hint">Theo team {{ chosenGroup?.name }}</small>
    </Field>
  </template>
  <Field v-else-if="roleCode !== 'advertiser'" :label="wanted ? `Quản lý trực tiếp (${wantedName})` : 'Quản lý trực tiếp'" :error="managerError">
    <Select
      v-if="wanted"
      v-model="managerId"
      :disabled="managerFromGroup"
      :options="managerOptions"
      searchable
      :placeholder="managerOptions.length ? `Chọn ${wantedName}` : `Chưa có ${wantedName} nào`"
    />
    <p v-else class="line-none">Vai trò này không có quản lý trực tiếp.</p>
    <small v-if="managerFromGroup" class="line-hint">Theo {{ groupKinds[wanted]?.label }} {{ chosenGroup?.name }}</small>
  </Field>
  <div v-if="chain.length" class="line-chain">
    <GitBranch :size="15" />
    <span>Nhánh:</span>
    <template v-for="(c, i) in chain" :key="i">
      <span class="line-chip"><small>{{ c.role }}</small>{{ c.name }}</span>
      <span v-if="i < chain.length - 1" class="line-sep">→</span>
    </template>
  </div>
</template>
<style scoped>
.line-span { grid-column: 1 / -1; }
.line-runs { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 6px; }
.line-run { display: inline-flex; align-items: center; gap: 6px; padding: 4px 6px 4px 10px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); font-size: .86rem; }
.line-run small { color: var(--hub-muted, var(--color-body-subtle)); font-family: ui-monospace, monospace; }
.line-run button { display: grid; place-items: center; width: 20px; height: 20px; border: 0; border-radius: 50%; background: transparent; color: inherit; font-size: 1rem; line-height: 1; cursor: pointer; }
.line-run button:hover { background: rgba(220, 38, 38, .15); color: #dc2626; }
.line-hint { color: var(--hub-muted, var(--color-body-subtle)); font-size: .76rem; }
.line-none { margin: 0; padding: 9px 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .86rem; }
.line-chain { grid-column: 1 / -1; display: flex; flex-wrap: wrap; align-items: center; gap: 6px; padding: 8px 10px; border-radius: 10px; font-size: .82rem; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent); color: var(--hub-muted, var(--color-body-subtle)); }
.line-chain > svg { color: var(--hub-accent, var(--color-brand)); }
.line-chip { display: inline-flex; align-items: baseline; gap: 5px; padding: 2px 9px; border-radius: 999px; background: var(--hub-card, #fff); border: 1px solid var(--hub-line, var(--color-border-default)); color: var(--hub-text, inherit); font-weight: 600; }
.line-chip small { font-weight: 700; font-size: .68rem; letter-spacing: .04em; text-transform: uppercase; color: var(--hub-accent, var(--color-brand)); }
.line-sep { opacity: .5; }
</style>
