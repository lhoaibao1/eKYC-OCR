<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { ArrowDown, ArrowUp, ChevronDown, FolderPlus, RotateCcw, Save, Trash2 } from "lucide-vue-next"
import IconPicker from "~/components/layout/IconPicker.vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { navIcon } from "~/lib/navIcons"
import type { MenuEntry } from "~/lib/navigation"
import { navLayoutKey, normalizeMenu, resolveMenu, tenantPages, useNavLayout } from "~/composables/useNavLayout"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { can } = useAccess()
const manage = computed(() => can("settings.manage"))
const client = useQueryClient()
const { query } = useNavLayout()

const entries = ref<MenuEntry[]>([])
const pristine = ref("")
function load(saved: MenuEntry[] | null | undefined) {
  entries.value = normalizeMenu(saved)
  pristine.value = JSON.stringify(entries.value)
}
watch(() => query.data.value, (res) => load(res?.data?.entries), { immediate: true })
const dirty = computed(() => JSON.stringify(entries.value) !== pristine.value)
const preview = computed(() => resolveMenu(entries.value))

const pageLabel = (path: string) => tenantPages.get(path)?.label ?? path
const pageIconKey = (path: string) => tenantPages.get(path)?.iconKey ?? "folder"
const folders = computed(() => entries.value.flatMap((e, i) => (e.type === "folder" ? [{ index: i, label: e.label }] : [])))
const placeOptions = computed(() => [{ value: "top", label: "Menu chính" }, ...folders.value.map((f) => ({ value: String(f.index), label: `Trong: ${f.label || "Thư mục"}` }))])

function move<T>(list: T[], i: number, step: number) {
  const to = i + step
  if (to < 0 || to >= list.length) return
  ;[list[i], list[to]] = [list[to], list[i]]
}
// Move a page to the top level (right after the folder it leaves) or into a folder.
function place(from: { folder: number | null; index: number }, target: string) {
  const current = from.folder === null ? "top" : String(from.folder)
  if (target === current) return
  let child: { path: string; icon?: string }
  if (from.folder === null) {
    const [e] = entries.value.splice(from.index, 1)
    if (e.type !== "link") return
    child = { path: e.path, icon: e.icon }
  } else {
    const f = entries.value[from.folder]
    if (f.type !== "folder") return
    ;[child] = f.items.splice(from.index, 1)
  }
  if (target === "top") {
    const at = from.folder === null ? entries.value.length : from.folder + 1
    entries.value.splice(at, 0, { type: "link", path: child.path, icon: child.icon })
    return
  }
  // indexes of folders after a removed top-level link shift by one
  let fi = Number(target)
  if (from.folder === null && from.index < fi) fi -= 1
  const f = entries.value[fi]
  if (f?.type === "folder") f.items.push(child)
}
function removeFolder(i: number) {
  const f = entries.value[i]
  if (f.type !== "folder") return
  entries.value.splice(i, 1, ...f.items.map((it): MenuEntry => ({ type: "link", path: it.path, icon: it.icon })))
}
const newFolder = ref("")
function addFolder() {
  const label = newFolder.value.trim()
  if (!label) return
  entries.value.push({ type: "folder", label, icon: "folder", items: [] })
  newFolder.value = ""
}

const saving = ref(false)
async function save(reset = false) {
  if (!reset && entries.value.some((e) => e.type === "folder" && !e.label.trim())) {
    toast({ tone: "error", title: "Mỗi thư mục cần có tên" })
    return
  }
  saving.value = true
  try {
    const body = { entries: reset ? [] : entries.value.filter((e) => e.type === "link" || e.items.length) }
    const res = await api<{ data: { entries: MenuEntry[] } | null }>("/api/v1/tenant/nav-layout", { method: "PUT", body })
    client.setQueryData(navLayoutKey, res)
    load(res.data?.entries)
    toast({ tone: "success", title: reset ? "Đã khôi phục menu mặc định" : "Đã lưu menu" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được menu") })
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <div class="menu-page">
    <PhoneHead title="Menu bên trái" />
    <div class="menu-top">
      <div>
        <NuxtLink to="/setting" class="menu-back">← Cài đặt</NuxtLink>
        <h1>Menu bên trái</h1>
      </div>
      <div class="menu-actions">
        <Button variant="ghost" type="button" :disabled="!manage || saving" @click="save(true)"><RotateCcw :size="15" /> Mặc định</Button>
        <Button type="button" :disabled="!manage || !dirty || saving" @click="save()"><Save :size="15" /> {{ "Lưu menu" }}</Button>
      </div>
    </div>
    <LoadingState v-if="query.isPending.value" />
    <div v-else class="menu-layout">
      <section class="nova-card menu-editor">
        <div class="menu-editor__head">
          <span>Mục</span><span>Vị trí</span>
        </div>
        <template v-for="(entry, i) in entries" :key="entry.type === 'link' ? entry.path : `f${i}`">
          <div v-if="entry.type === 'link'" class="menu-row">
            <IconPicker v-model="entry.icon" :fallback="pageIconKey(entry.path)" :disabled="!manage" :label="`Icon của ${pageLabel(entry.path)}`" />
            <span class="menu-row__label">{{ pageLabel(entry.path) }}</span>
            <button type="button" class="menu-icon" aria-label="Lên" :disabled="!manage || i === 0" @click="move(entries, i, -1)"><ArrowUp :size="15" /></button>
            <button type="button" class="menu-icon" aria-label="Xuống" :disabled="!manage || i === entries.length - 1" @click="move(entries, i, 1)"><ArrowDown :size="15" /></button>
            <div class="menu-place"><Select :key="`top-${entry.path}-${folders.map((f) => f.label).join()}`" model-value="top" :options="placeOptions" placeholder="" :disabled="!manage" :aria-label="`Vị trí của ${pageLabel(entry.path)}`" @update:model-value="place({ folder: null, index: i }, $event)" /></div>
          </div>
          <div v-else class="menu-folder">
            <div class="menu-row menu-row--folder">
              <IconPicker v-model="entry.icon" fallback="folder" :disabled="!manage" label="Icon thư mục" />
              <Input v-model="entry.label" maxlength="40" placeholder="Tên thư mục" :disabled="!manage" aria-label="Tên thư mục" />
              <button type="button" class="menu-icon" aria-label="Lên" :disabled="!manage || i === 0" @click="move(entries, i, -1)"><ArrowUp :size="15" /></button>
              <button type="button" class="menu-icon" aria-label="Xuống" :disabled="!manage || i === entries.length - 1" @click="move(entries, i, 1)"><ArrowDown :size="15" /></button>
              <button type="button" class="menu-icon menu-icon--danger" title="Bỏ thư mục, các trang bên trong ra menu chính" aria-label="Bỏ thư mục" :disabled="!manage" @click="removeFolder(i)"><Trash2 :size="15" /></button>
            </div>
            <div v-for="(child, c) in entry.items" :key="child.path" class="menu-row menu-row--child">
              <IconPicker v-model="child.icon" :fallback="pageIconKey(child.path)" :disabled="!manage" :label="`Icon của ${pageLabel(child.path)}`" />
              <span class="menu-row__label">{{ pageLabel(child.path) }}</span>
              <button type="button" class="menu-icon" aria-label="Lên" :disabled="!manage || c === 0" @click="move(entry.items, c, -1)"><ArrowUp :size="15" /></button>
              <button type="button" class="menu-icon" aria-label="Xuống" :disabled="!manage || c === entry.items.length - 1" @click="move(entry.items, c, 1)"><ArrowDown :size="15" /></button>
              <div class="menu-place"><Select :key="`${i}-${child.path}-${folders.map((f) => f.label).join()}`" :model-value="String(i)" :options="placeOptions" placeholder="" :disabled="!manage" :aria-label="`Vị trí của ${pageLabel(child.path)}`" @update:model-value="place({ folder: i, index: c }, $event)" /></div>
            </div>
            <p v-if="!entry.items.length" class="menu-empty">Thư mục trống. Chọn “Vị trí” của một trang để đưa vào đây; thư mục trống không được lưu.</p>
          </div>
        </template>
        <form v-if="manage" class="menu-new" @submit.prevent="addFolder">
          <Input v-model="newFolder" maxlength="40" placeholder="Tên thư mục mới" aria-label="Tên thư mục mới" />
          <Button type="submit" variant="outline" :disabled="!newFolder.trim()"><FolderPlus :size="15" /> Thêm thư mục</Button>
        </form>
      </section>

      <aside class="menu-side">
        <section class="nova-card">
          <h2 class="nova-wh__title">Xem trước</h2>
          <ul class="menu-preview">
            <li v-for="entry in preview" :key="entry.key">
              <template v-if="entry.type === 'link'">
                <span class="menu-preview__row"><component :is="entry.item.icon" :size="17" /> {{ entry.item.label }}</span>
              </template>
              <template v-else>
                <span class="menu-preview__row menu-preview__row--folder"><component :is="entry.icon" :size="17" /> {{ entry.label || "Thư mục" }} <ChevronDown :size="14" class="menu-preview__chev" /></span>
                <ul>
                  <li v-for="item in entry.items" :key="item.to"><span class="menu-preview__row"><component :is="item.icon" :size="15" /> {{ item.label }}</span></li>
                </ul>
              </template>
            </li>
          </ul>
        </section>
        <section class="nova-card menu-help">
          <h2 class="nova-wh__title">Cách dùng</h2>
          <ul>
            <li>Trang để ở <b>Menu chính</b> hiện thẳng trên sidebar. Chọn một thư mục ở cột <b>Vị trí</b> để gom trang vào đó.</li>
            <li>Mỗi lúc chỉ mở một thư mục. Khi thu sidebar, rê chuột vào icon thư mục để xem các trang bên trong.</li>
            <li>Bấm ô icon bên trái để đổi icon cho trang hoặc thư mục.</li>
            <li>Menu chỉ sắp chỗ. Ai thấy trang nào vẫn theo Phân quyền.</li>
          </ul>
        </section>
      </aside>
    </div>
  </div>
</template>
<style scoped>
.menu-page { display: grid; gap: 14px; }
.menu-top { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 12px; }
.menu-top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.menu-back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.menu-actions { display: flex; gap: 8px; }
.menu-layout { display: grid; grid-template-columns: minmax(0, 1fr) minmax(260px, 340px); gap: 16px; align-items: start; }
.menu-editor { display: grid; gap: 6px; }
.menu-editor__head { display: flex; justify-content: space-between; padding: 0 4px 6px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .78rem; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
.menu-editor__head span:last-child { width: 12rem; }
.menu-row { display: grid; grid-template-columns: 38px minmax(0, 1fr) 30px 30px 12rem; align-items: center; gap: 8px; padding: 6px; border-radius: 12px; }
.menu-row:hover { background: color-mix(in srgb, currentColor 3%, transparent); }
.menu-row__label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.menu-row--folder { grid-template-columns: 38px minmax(0, 1fr) 30px 30px 30px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent); }
.menu-folder { display: grid; gap: 2px; padding: 4px; border: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 14px; }
.menu-row--child { margin-left: 22px; padding-left: 10px; border-left: 1px solid var(--hub-line, var(--color-border-default)); border-radius: 0 12px 12px 0; }
.menu-empty { margin: 4px 0 6px 32px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .82rem; }
.menu-place :deep(.hub-field) { height: 2.2rem; font-size: .84rem; }
.menu-icon { display: grid; place-items: center; width: 30px; height: 30px; border: 0; border-radius: 8px; background: transparent; color: var(--hub-muted, var(--color-body-subtle)); cursor: pointer; }
.menu-icon:hover:not(:disabled) { background: color-mix(in srgb, currentColor 10%, transparent); color: inherit; }
.menu-icon:disabled { opacity: .3; cursor: not-allowed; }
.menu-icon--danger:hover:not(:disabled) { background: rgba(220, 38, 38, .1); color: #dc2626; }
.menu-new { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; margin-top: 8px; padding-top: 12px; border-top: 1px solid var(--hub-line, var(--color-border-default)); }
.menu-side { position: sticky; top: calc(var(--hub-topbar-h, 88px) + 16px); display: grid; gap: 16px; }
.menu-preview, .menu-preview ul { display: grid; gap: 2px; margin: 10px 0 0; padding: 0; list-style: none; }
.menu-preview ul { margin: 2px 0 4px 16px; padding-left: 10px; border-left: 1px solid var(--hub-line, var(--color-border-default)); }
.menu-preview__row { display: flex; align-items: center; gap: 10px; padding: 7px 10px; border-radius: 10px; font-size: .9rem; }
.menu-preview__row--folder { font-weight: 600; }
.menu-preview__chev { margin-left: auto; opacity: .5; transform: rotate(180deg); }
.menu-help ul { display: grid; gap: 8px; margin: 10px 0 0; padding-left: 18px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .86rem; line-height: 1.5; }
@media (max-width: 1100px) { .menu-layout { grid-template-columns: minmax(0, 1fr); } .menu-side { position: static; } }
@media (max-width: 640px) { .menu-row { grid-template-columns: 38px minmax(0, 1fr) 30px 30px; } .menu-place { grid-column: 2 / -1; } .menu-editor__head { display: none; } }
</style>
