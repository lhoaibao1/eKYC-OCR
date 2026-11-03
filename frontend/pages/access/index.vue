<script setup lang="ts">
import { Check, Lock, Minus, RotateCcw, Save, Search } from "lucide-vue-next"
import { api, ApiError } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Role = { id: string; code: string; name: string; scope: string; locked: boolean; members: number; permissions: string[] }
type Member = { id: string; email: string; display_name: string; status: string; roles?: string[]; overrides?: Record<string, string>; manager?: { id: string; name: string } | null; code?: string; uid?: string }
type Effect = "" | "allow" | "deny"

// Labels for the permission keys the API knows. Anything new shows under "Khác" with its raw key.
const groups: { label: string; keys: [string, string][] }[] = [
  { label: "Chiến dịch", keys: [["campaigns.read", "Xem chiến dịch"], ["campaigns.manage", "Quản lý chiến dịch"]] },
  { label: "Advertiser và dự án", keys: [["advertisers.read", "Xem Advertiser"], ["advertisers.manage", "Quản lý Advertiser"], ["projects.read", "Xem dự án"], ["projects.manage", "Quản lý dự án"]] },
  { label: "Publisher", keys: [["publishers.read", "Xem Publisher"], ["publishers.manage", "Quản lý Publisher"]] },
  { label: "Link và tích hợp", keys: [["tracking.manage", "Tạo link"], ["postback.manage", "Quản lý postback"], ["integrations.manage", "Tích hợp dự án"]] },
  { label: "Số liệu", keys: [["clicks.read", "Xem click"], ["conversions.read", "Xem đơn hàng"], ["leads.read", "Xem lead, báo mất đơn"], ["fe_leads.read", "Xem Lead FE Credit"], ["leads.manage", "Xử lý lead (đổi trạng thái)"], ["lost_orders.manage", "Xử lý báo mất đơn (ADV xác nhận / từ chối)"], ["reports.read", "Xem báo cáo"]] },
  { label: "Tài chính", keys: [["reconcile.read", "Xem Đối soát (lead đã duyệt và thanh toán hoa hồng)"], ["reconcile.assign","Gán Publisher trên Đối soát"], ["finance.read", "Xem hoa hồng"], ["finance.manage", "Quản lý hoa hồng"], ["commission.pricing", "Khoán hoa hồng (đặt giá cho từng người)"], ["commission.split", "Chia hoa hồng cho người dưới mình"], ["wallet.withdraw", "Xem số dư và rút tiền của mình"], ["payments.manage", "Quản lý thanh toán"], ["doisoat.access", "Vào App Đối soát"]] },
  { label: "Hệ thống", keys: [["members.read", "Xem thành viên"], ["members.manage", "Quản lý thành viên"], ["rbac.manage", "Phân quyền"], ["settings.manage", "Cài đặt, giao diện"], ["notifications.read", "Xem thông báo"], ["audit.read", "Xem nhật ký"]] },
]
const hidden = new Set(["api_licenses.manage", "usage.read"])
const scopes = [
  { value: "SELF", label: "Của mình" },
  { value: "TEAM", label: "Nhóm" },
  { value: "LINE", label: "Tuyến" },
  { value: "DEPARTMENT", label: "Phòng ban" },
  { value: "TENANT", label: "Toàn bộ" },
]


const tab = ref<"roles" | "users">("roles")
// Phone (concept N06, 2026-10-11): one role at a time — its scope and a switch per permission.
const phone = usePhone()
const phoneRole = ref("")
const roles = ref<Role[]>([])
const members = ref<Member[]>([])
const keys = ref<string[]>([])
const pending = ref(true)
const loadError = ref("")

const matrix = computed(() => {
  const known = new Set(groups.flatMap((g) => g.keys.map(([k]) => k)))
  const extra = keys.value.filter((k) => !known.has(k) && !hidden.has(k)).map((k): [string, string] => [k, k])
  const list = groups.map((g) => ({ ...g, keys: g.keys.filter(([k]) => keys.value.includes(k)) })).filter((g) => g.keys.length)
  return extra.length ? [...list, { label: "Khác", keys: extra }] : list
})

async function load() {
  loadError.value = ""
  try {
    const [roleRes, memberRes, keyRes] = await Promise.all([
      api<{ data: Role[] }>("/api/v1/tenant/roles"),
      api<{ data: Member[] }>("/api/v1/tenant/members"),
      api<{ data: string[] }>("/api/v1/tenant/permissions"),
    ])
    roles.value = roleRes.data || []
    members.value = memberRes.data || []
    keys.value = keyRes.data || []
    resetRoles()
    resetUser()
  } catch (err) {
    loadError.value = errorMessage(err, "Không tải được phân quyền")
  } finally {
    pending.value = false
  }
}
onMounted(load)

// ---- by role ----
const draft = ref<Record<string, { scope: string; perms: Set<string> }>>({})
const saving = ref(false)
function resetRoles() {
  draft.value = Object.fromEntries(roles.value.map((r) => [r.id, { scope: r.scope, perms: new Set(r.permissions) }]))
}
const changed = computed(() =>
  roles.value.filter((r) => {
    const d = draft.value[r.id]
    if (!d || r.locked) return false
    const own = r.permissions.filter((k) => !hidden.has(k))
    return d.scope !== r.scope || d.perms.size !== own.length || own.some((k) => !d.perms.has(k))
  }),
)
function has(role: Role, key: string) {
  return role.locked || Boolean(draft.value[role.id]?.perms.has(key))
}
function toggle(role: Role, key: string) {
  if (role.locked) return
  const set = draft.value[role.id].perms
  if (set.has(key)) set.delete(key)
  else set.add(key)
  draft.value = { ...draft.value }
}
async function saveRoles() {
  saving.value = true
  try {
    for (const role of changed.value) {
      const d = draft.value[role.id]
      await api(`/api/v1/tenant/roles/${role.id}`, { method: "PUT", body: { scope: d.scope, permissions: [...d.perms].filter((k) => !hidden.has(k)) } })
    }
    toast({ tone: "success", title: "Đã lưu phân quyền" })
    await load()
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được phân quyền") })
  } finally {
    saving.value = false
  }
}

// ---- by user ----
const search = ref("")
const picked = ref("")
const userRole = ref("")
const userOverrides = ref<Record<string, Effect>>({})
const visibleMembers = computed(() => {
  const q = search.value.trim().toLowerCase()
  return members.value.filter((m) => !q || m.email.toLowerCase().includes(q) || (m.display_name || "").toLowerCase().includes(q))
})
const current = computed(() => members.value.find((m) => m.id === picked.value))
const roleOf = (m?: Member) => roles.value.find((r) => r.id === m?.roles?.[0])
const currentRole = computed(() => roles.value.find((r) => r.id === userRole.value))
const isAdmin = computed(() => Boolean(currentRole.value?.locked))
const roleOptions = computed(() => [{ value: "", label: "Chưa gán" }, ...roles.value.map((r) => ({ value: r.id, label: r.name }))])
function resetUser() {
  if (!picked.value && members.value.length) picked.value = members.value[0].id
  const m = current.value
  userRole.value = m?.roles?.[0] ?? ""
  userOverrides.value = { ...((m?.overrides ?? {}) as Record<string, Effect>) }
}
watch(picked, resetUser)
const fromRole = (key: string) => Boolean(currentRole.value && (currentRole.value.locked || currentRole.value.permissions.includes(key)))
function effective(key: string) {
  if (isAdmin.value) return true
  const o = userOverrides.value[key]
  return o === "deny" ? false : o === "allow" ? true : fromRole(key)
}
function setEffect(key: string, effect: Effect) {
  const next = { ...userOverrides.value }
  if (effect) next[key] = effect
  else delete next[key]
  userOverrides.value = next
}
const userDirty = computed(() => {
  const m = current.value
  if (!m) return false
  const saved = m.overrides ?? {}
  const a = Object.entries(userOverrides.value).sort().join()
  const b = Object.entries(saved).sort().join()
  return userRole.value !== (m.roles?.[0] ?? "") || (!isAdmin.value && a !== b)
})
const userSaving = ref(false)
async function saveUser() {
  const m = current.value
  if (!m) return
  userSaving.value = true
  try {
    if (userRole.value !== (m.roles?.[0] ?? "")) {
      await api(`/api/v1/tenant/members/${m.id}/roles`, { method: "PUT", body: { role_ids: userRole.value ? [userRole.value] : [] } })
    }
    if (!isAdmin.value) await api(`/api/v1/tenant/members/${m.id}/overrides`, { method: "PUT", body: { overrides: userOverrides.value } })
    toast({ tone: "success", title: "Đã lưu quyền của " + (m.display_name || m.email) })
    await load()
  } catch (err) {
    const lastAdmin = err instanceof ApiError && err.code === "last_admin"
    toast({ tone: "error", title: lastAdmin ? "Không thể gỡ Admin cuối cùng" : errorMessage(err, "Không lưu được") })
  } finally {
    userSaving.value = false
  }
}
const overrideCount = (m: Member) => Object.keys(m.overrides ?? {}).length
</script>
<template>
  <div class="access">
    <PageHeader v-if="phone" title="Phân quyền" description="Theo vai trò hoặc từng người" />
    <div class="access-top">
      <h1 v-if="!phone" class="access-title">Phân quyền</h1>
      <div class="access-tabs" role="tablist">
        <button type="button" role="tab" :aria-selected="tab === 'roles'" @click="tab = 'roles'">Theo vai trò</button>
        <button type="button" role="tab" :aria-selected="tab === 'users'" @click="tab = 'users'">Theo người dùng</button>
      </div>
    </div>
    <LoadingState v-if="pending" />
    <ErrorState v-else-if="loadError" :title="loadError" body="Thử tải lại trang." />

    <section v-else-if="tab === 'roles' && phone" class="access-phone">
      <div class="access-chips">
        <button v-for="role in roles" :key="role.id" type="button" :aria-pressed="(phoneRole || roles[0]?.id) === role.id" @click="phoneRole = role.id">{{ role.name }}<i v-if="changed.includes(role)" /></button>
      </div>
      <template v-for="role in roles.filter((r) => r.id === (phoneRole || roles[0]?.id))" :key="role.id">
        <div class="nova-card access-pcard access-pscope">
          <b>Phạm vi dữ liệu</b>
          <span v-if="role.locked" class="access-muted">Toàn bộ</span>
          <span v-else-if="role.code === 'advertiser'" class="access-muted">Theo nhà Advertiser</span>
          <Select v-else-if="draft[role.id]" v-model="draft[role.id]!.scope" :options="scopes" placeholder="" :aria-label="`Phạm vi của ${role.name}`" />
        </div>
        <p v-if="role.locked" class="access-muted">{{ role.name }} luôn có toàn quyền, không chỉnh riêng được.</p>
        <div v-for="group in matrix" :key="group.label" class="nova-card access-pcard">
          <b class="access-pgroup">{{ group.label }}</b>
          <label v-for="[key, label] in group.keys" :key="key" class="access-switch">
            <span>{{ label }}</span>
            <input type="checkbox" role="switch" :checked="has(role, key)" :disabled="role.locked" :aria-label="`${role.name}: ${label}`" @change="toggle(role, key)" />
          </label>
        </div>
      </template>
      <div class="mx-actionbar">
        <button type="button" class="mx-btn mx-btn--ghost" :disabled="!changed.length || saving" @click="resetRoles">Hoàn tác</button>
        <button type="button" class="mx-btn" :disabled="!changed.length || saving" @click="saveRoles">{{ changed.length ? `Lưu (${changed.length} vai trò)` : "Lưu" }}</button>
      </div>
    </section>

    <section v-else-if="tab === 'roles'" class="nova-card access-card">
      <div class="access-card__bar">
        <Button variant="ghost" type="button" :disabled="!changed.length || saving" @click="resetRoles"><RotateCcw :size="15" /> Hoàn tác</Button>
        <Button type="button" :disabled="!changed.length || saving" @click="saveRoles"><Save :size="15" /> {{ changed.length ? `Lưu (${changed.length} vai trò)` : "Lưu" }}</Button>
      </div>
      <div class="access-scroll">
        <table class="access-table">
          <thead>
            <tr>
              <th>Quyền</th>
              <th v-for="role in roles" :key="role.id" :class="{ 'is-changed': changed.includes(role) }">
                {{ role.name }} <Lock v-if="role.locked" :size="12" />
                <small>{{ role.members }} người</small>
              </th>
            </tr>
          </thead>
          <tbody>
            <tr class="access-table__scope">
              <td>Phạm vi dữ liệu</td>
              <td v-for="role in roles" :key="role.id">
                <span v-if="role.locked" class="access-muted">Toàn bộ</span>
                <span v-else-if="role.code === 'advertiser'" class="access-muted">Theo nhà Advertiser</span>
                <Select v-else-if="draft[role.id]" v-model="draft[role.id].scope" :options="scopes" placeholder="" :aria-label="`Phạm vi của ${role.name}`" />
              </td>
            </tr>
            <template v-for="group in matrix" :key="group.label">
              <tr class="access-table__group"><td :colspan="roles.length + 1">{{ group.label }}</td></tr>
              <tr v-for="[key, label] in group.keys" :key="key">
                <td :title="key">{{ label }}</td>
                <td v-for="role in roles" :key="role.id" class="access-table__cell">
                  <input type="checkbox" :checked="has(role, key)" :disabled="role.locked" :aria-label="`${role.name}: ${label}`" @change="toggle(role, key)" />
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </section>

    <section v-else-if="phone" class="access-phone">
      <template v-if="!current">
        <label class="mx-search accu-search"><Search :size="20" /><input v-model="search" type="text" inputmode="search" enterkeyhint="search" autocomplete="off" autocorrect="off" spellcheck="false" placeholder="Tìm người dùng" aria-label="Tìm người dùng" /></label>
        <section class="mx-card">
          <button v-for="m in visibleMembers" :key="m.id" type="button" class="mx-row" @click="picked = m.id">
            <span class="mx-row__main"><b>{{ m.display_name || m.email }}</b><small>{{ roleOf(m)?.name ?? "Chưa gán" }}<template v-if="overrideCount(m)"> · {{ overrideCount(m) }} quyền riêng</template></small></span>
          </button>
          <p v-if="!visibleMembers.length" class="access-muted">Không có ai.</p>
        </section>
      </template>
      <template v-else>
        <section class="mx-card accu-head">
          <div class="mx-sect"><h2>{{ current.display_name || current.email }}</h2><button type="button" @click="picked = ''">Đổi người</button></div>
          <small class="access-muted">{{ current.email }}<template v-if="current.manager"> · Quản lý: {{ current.manager.name }}</template> · Mã NV {{ current.code || "—" }} · UID {{ current.uid || "—" }}</small>
          <label class="mx-field"><span>Vai trò</span><Select v-model="userRole" :options="roleOptions" placeholder="" aria-label="Vai trò" /></label>
          <p v-if="isAdmin" class="mx-alert"><Lock :size="16" /> Admin luôn có toàn quyền, không chỉnh riêng được.</p>
        </section>
        <section v-for="group in matrix" :key="group.label" class="mx-card accu-group">
          <div class="mx-sect"><h2>{{ group.label }}</h2></div>
          <div v-for="[key, label] in group.keys" :key="key" class="accu-perm" :class="{ 'accu-perm--own': userOverrides[key] }">
            <div class="accu-perm__top">
              <b>{{ label }}</b>
              <span class="accu-res" :class="effective(key) ? 'accu-res--yes' : 'accu-res--no'">{{ effective(key) ? "Được" : "Không" }}</span>
            </div>
            <small>Theo vai trò: {{ fromRole(key) ? "có" : "không" }}</small>
            <div class="accu-seg" role="radiogroup" :aria-label="label">
              <button type="button" role="radio" :aria-checked="!userOverrides[key]" :disabled="isAdmin" @click="setEffect(key, '')">Theo vai trò</button>
              <button type="button" role="radio" data-kind="allow" :aria-checked="userOverrides[key] === 'allow'" :disabled="isAdmin" @click="setEffect(key, 'allow')">Cho phép</button>
              <button type="button" role="radio" data-kind="deny" :aria-checked="userOverrides[key] === 'deny'" :disabled="isAdmin" @click="setEffect(key, 'deny')">Chặn</button>
            </div>
          </div>
        </section>
        <div class="mx-actionbar">
          <button type="button" class="mx-btn mx-btn--ghost" :disabled="!userDirty || userSaving" @click="resetUser">Hoàn tác</button>
          <button type="button" class="mx-btn" :disabled="!userDirty || userSaving" @click="saveUser">Lưu</button>
        </div>
      </template>
    </section>

    <section v-else class="access-users">
      <aside class="nova-card access-people">
        <label class="access-search"><Search :size="15" /><input v-model="search" type="text" inputmode="search" enterkeyhint="search" autocomplete="off" placeholder="Tìm người dùng" /></label>
        <ul>
          <li v-for="m in visibleMembers" :key="m.id">
            <button type="button" :aria-current="picked === m.id" @click="picked = m.id">
              <strong>{{ m.display_name || m.email }}</strong>
              <small>{{ roleOf(m)?.name ?? "Chưa gán" }}<template v-if="overrideCount(m)"> · {{ overrideCount(m) }} quyền riêng</template></small>
            </button>
          </li>
          <li v-if="!visibleMembers.length" class="access-muted">Không có ai.</li>
        </ul>
      </aside>

      <div v-if="current" class="nova-card access-card">
        <div class="access-user__head">
          <div>
            <strong>{{ current.display_name || current.email }}</strong>
            <small>{{ current.email }}<template v-if="current.manager"> · Quản lý: {{ current.manager.name }}</template></small>
          </div>
          <p class="access-code" title="Mã tự cấp theo thứ tự, không sửa được"><label>Mã NV</label><b>{{ current.code || "—" }}</b><label>UID</label><b>{{ current.uid || "—" }}</b></p>
          <div class="access-user__role"><Select v-model="userRole" :options="roleOptions" placeholder="" aria-label="Vai trò" /></div>
          <Button variant="ghost" type="button" :disabled="!userDirty || userSaving" @click="resetUser"><RotateCcw :size="15" /> Hoàn tác</Button>
          <Button type="button" :disabled="!userDirty || userSaving" @click="saveUser"><Save :size="15" /> Lưu</Button>
        </div>
        <p v-if="isAdmin" class="access-note"><Lock :size="14" /> Admin luôn có toàn quyền, không chỉnh riêng được.</p>
        <div class="access-scroll">
          <table class="access-table access-table--user">
            <thead>
              <tr><th>Quyền</th><th>Theo vai trò</th><th>Quyền riêng</th><th>Kết quả</th></tr>
            </thead>
            <tbody>
              <template v-for="group in matrix" :key="group.label">
                <tr class="access-table__group"><td colspan="4">{{ group.label }}</td></tr>
                <tr v-for="[key, label] in group.keys" :key="key" :class="{ 'is-overridden': userOverrides[key] }">
                  <td :title="key">{{ label }}</td>
                  <td class="access-table__cell"><Check v-if="fromRole(key)" :size="16" class="access-yes" /><Minus v-else :size="16" class="access-no" /></td>
                  <td>
                    <div class="access-effect" role="radiogroup" :aria-label="label">
                      <button type="button" role="radio" :aria-checked="!userOverrides[key]" :disabled="isAdmin" @click="setEffect(key, '')">Theo vai trò</button>
                      <button type="button" role="radio" data-kind="allow" :aria-checked="userOverrides[key] === 'allow'" :disabled="isAdmin" @click="setEffect(key, 'allow')">Cho phép</button>
                      <button type="button" role="radio" data-kind="deny" :aria-checked="userOverrides[key] === 'deny'" :disabled="isAdmin" @click="setEffect(key, 'deny')">Chặn</button>
                    </div>
                  </td>
                  <td class="access-table__cell"><Check v-if="effective(key)" :size="16" class="access-yes" /><Minus v-else :size="16" class="access-no" /></td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>
      </div>
    </section>
  </div>
</template>
<style scoped>
.accu-search { margin-top: 0; }
.accu-head, .accu-group { gap: 10px; }
.accu-perm { display: flex; flex-direction: column; gap: 6px; padding: 12px 0; border-top: 1px solid var(--mx-line); }
.accu-perm:first-of-type { border-top: 0; }
.accu-perm--own { background: linear-gradient(90deg, var(--mx-violet-t), transparent); margin: 0 -16px; padding-left: 16px; padding-right: 16px; }
.accu-perm__top { display: flex; justify-content: space-between; gap: 10px; align-items: center; }
.accu-perm__top b { font-size: 14px; }
.accu-perm small { font-size: 12px; color: var(--mx-muted); }
.accu-res { flex-shrink: 0; height: 24px; padding: 0 10px; border-radius: 999px; font-size: 11.5px; font-weight: 800; display: inline-flex; align-items: center; }
.accu-res--yes { color: var(--mx-green); background: var(--mx-green-t); }
.accu-res--no { color: var(--mx-muted); background: color-mix(in srgb, var(--mx-muted) 12%, transparent); }
.accu-seg { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 4px; padding: 4px; border-radius: 14px; background: color-mix(in srgb, var(--mx-muted) 8%, transparent); }
.accu-seg button { height: 38px; border: 0; border-radius: 11px; background: transparent; color: var(--mx-muted); font: inherit; font-size: 13px; font-weight: 700; }
.accu-seg button[aria-checked="true"] { background: var(--mx-card); color: var(--mx-violet); box-shadow: var(--mx-shadow); }
.accu-seg button[data-kind="allow"][aria-checked="true"] { color: var(--mx-green); }
.accu-seg button[data-kind="deny"][aria-checked="true"] { color: var(--mx-red); }
.access { display: grid; gap: 14px; }
.access-top { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; }
.access-title { margin: 0; font-size: 1.6rem; font-weight: 600; }
.access-tabs { display: inline-flex; gap: 4px; padding: 4px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 999px; background: var(--hub-card, var(--color-neutral-primary)); }
.access-tabs button { padding: 7px 16px; border: 0; border-radius: 999px; background: transparent; color: var(--hub-muted, var(--color-body-subtle)); font: inherit; cursor: pointer; transition: background-color .15s ease, color .15s ease; }
.access-tabs button[aria-selected="true"] { background: var(--hub-accent, var(--color-brand)); color: #fff !important; font-weight: 600; }
.access-card { display: grid; gap: 12px; min-width: 0; }
.access-card__bar { display: flex; justify-content: flex-end; gap: 8px; }
/* The table scrolls inside its own box; header row and first column stay in view. */
.access-scroll { max-height: calc(100vh - var(--hub-topbar-h, 88px) - 190px); min-height: 240px; overflow: auto; overscroll-behavior: contain; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 10px; }
.access-table { width: 100%; min-width: 820px; border-collapse: separate; border-spacing: 0; font-size: .88rem; }
.access-table--user { min-width: 620px; }
.access-table th { position: sticky; top: 0; z-index: 2; padding: 10px 8px; background: var(--hub-card, var(--color-neutral-primary)); color: var(--hub-muted, var(--color-body-subtle)); font-weight: 600; text-align: center; white-space: nowrap; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
.access-table th small { display: block; font-weight: 400; font-size: .75rem; }
.access-table th:first-child, .access-table td:first-child { position: sticky; left: 0; z-index: 1; text-align: left; background: var(--hub-card, var(--color-neutral-primary)); }
.access-table th:first-child { z-index: 3; }
.access-table th.is-changed { color: var(--hub-accent, var(--color-brand)); }
.access-table td { padding: 8px; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
.access-table td:first-child { min-width: 190px; }
.access-table__cell { text-align: center; }
.access-table__cell input { width: 17px; height: 17px; accent-color: var(--hub-accent, var(--color-brand)); cursor: pointer; }
.access-table__cell input:disabled { cursor: not-allowed; opacity: .6; }
.access-table__group td { padding-top: 14px; font-weight: 600; font-size: .78rem; text-transform: uppercase; letter-spacing: .04em; color: var(--hub-muted, var(--color-body-subtle)); }
.access-table__scope td { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 5%, var(--hub-card, #fff)); }
.access-table__scope td:not(:first-child) { min-width: 118px; }
.access-table__scope :deep(.hub-field) { height: 2.1rem; font-size: .8rem; }
.access-table tr.is-overridden td { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, var(--hub-card, #fff)); }
.access-yes { color: #16a34a; }
.access-no { color: var(--hub-muted, var(--color-body-subtle)); opacity: .6; }
.access-muted { color: var(--hub-muted, var(--color-body-subtle)); font-size: .82rem; }
.access-users { display: grid; grid-template-columns: 280px minmax(0, 1fr); gap: 14px; align-items: start; }
.access-people { display: grid; gap: 10px; padding: 12px; }
.access-people ul { display: grid; gap: 2px; max-height: calc(100vh - var(--hub-topbar-h, 88px) - 170px); margin: 0; padding: 0; overflow: auto; overscroll-behavior: contain; list-style: none; }
.access-people li button { display: grid; width: 100%; gap: 2px; padding: 9px 10px; border: 0; border-radius: 10px; background: transparent; color: inherit; text-align: left; cursor: pointer; transition: background-color .15s ease; }
.access-people li button:hover { background: color-mix(in srgb, currentColor 6%, transparent); }
.access-people li button[aria-current="true"] { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 14%, transparent); }
.access-people small, .access-user__head small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .8rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.access-search { display: flex; align-items: center; gap: 8px; height: 2.4rem; padding: 0 12px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 999px; color: var(--hub-muted, var(--color-body-subtle)); }
.access-search input { flex: 1; min-width: 0; border: 0 !important; background: transparent !important; box-shadow: none !important; padding: 0 !important; outline: none; color: var(--hub-text, inherit); }
.access-user__head { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
.access-user__head > div:first-child { display: grid; flex: 1; min-width: 160px; }
.access-user__role { width: 11rem; }
.access-code { display: flex; align-items: center; gap: 6px; margin-left: auto; padding: 4px 4px 4px 10px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 10px; }
.access-code label { font-size: .75rem; color: var(--hub-muted, var(--color-body-subtle)); }
.access-code b { font-family: ui-monospace, monospace; font-weight: 600; letter-spacing: .04em; margin-right: 6px; }
.access-note { display: flex; align-items: center; gap: 6px; margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .85rem; }
.access-effect { display: inline-grid; grid-template-columns: repeat(3, auto); padding: 3px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 999px; }
.access-effect button { padding: 4px 10px; border: 0; border-radius: 999px; background: transparent; color: var(--hub-muted, var(--color-body-subtle)); font: inherit; font-size: .78rem; white-space: nowrap; cursor: pointer; transition: background-color .15s ease, color .15s ease; }
.access-effect button[aria-checked="true"] { background: var(--hub-line, #e4e4e7); color: var(--hub-text, inherit); }
.access-effect button[data-kind="allow"][aria-checked="true"] { background: #16a34a; color: #fff; }
.access-effect button[data-kind="deny"][aria-checked="true"] { background: #dc2626; color: #fff; }
.access-effect button:disabled { cursor: not-allowed; opacity: .5; }
@media (max-width: 900px) { .access-users { grid-template-columns: minmax(0, 1fr); } .access-people ul { max-height: 240px; } }
.access-phone { display: grid; gap: 12px; padding-bottom: 120px; }
.access-chips { display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; }
.access-chips button { position: relative; flex-shrink: 0; height: 38px; padding: 0 16px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-card, var(--color-surface)); color: inherit; font: inherit; font-size: .88rem; font-weight: 700; cursor: pointer; }
.access-chips button[aria-pressed="true"] { background: var(--hub-accent, #6d4aff); border-color: transparent; color: #fff; }
.access-chips i { position: absolute; top: 4px; right: 6px; width: 7px; height: 7px; border-radius: 50%; background: #f59e0b; }
.access-pcard { display: grid; gap: 0; padding: 12px 16px; border-radius: 20px; }
.access-pscope { grid-template-columns: auto minmax(0, 1fr); align-items: center; gap: 12px; }
.access-pgroup { font-size: .76rem; letter-spacing: .04em; text-transform: uppercase; color: var(--hub-muted, var(--color-body-subtle)); padding-bottom: 4px; }
.access-switch { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 10px 0; border-top: 1px solid var(--hub-line, var(--color-border-default)); font-size: .9rem; cursor: pointer; }
.access-switch input { appearance: none; flex-shrink: 0; width: 44px; height: 26px; border-radius: 13px; background: var(--hub-line, #e5e7eb); position: relative; cursor: pointer; transition: background .15s; }
.access-switch input::after { content: ""; position: absolute; top: 3px; left: 3px; width: 20px; height: 20px; border-radius: 50%; background: #fff; transition: left .15s; box-shadow: 0 1px 3px rgba(0, 0, 0, .2); }
.access-switch input:checked { background: var(--hub-accent, #6d4aff); }
.access-switch input:checked::after { left: 21px; }
.access-switch input:disabled { opacity: .5; }
@media (max-width: 767px) {
  .access-users { grid-template-columns: minmax(0, 1fr) !important; }
}
</style>
