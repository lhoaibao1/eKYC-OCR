<script setup lang="ts">
import { Lock } from "lucide-vue-next"
import { ChevronDown, ChevronUp, ChevronLeft, ChevronRight, Menu, X } from "lucide"
import type { NavGroup, NavItem } from "~/lib/navigation"
import type { ResolvedEntry } from "~/composables/useNavLayout"

const props = defineProps<{ groups: NavGroup[]; menu?: ResolvedEntry[]; collapsed?: boolean; plane: "tenant" | "control"; open?: boolean }>()
const look = useAppearance()
const brandName = computed(() => look.data.value?.data.sidebar_title || look.data.value?.data.product_name || "3RDHub Vietnam")
// Dark mode uses the dark variant when one was uploaded, otherwise the normal logo.
const mine = useLook() // personal light/dark and interface win over the unit default
const dark = computed(() => (mine.value?.color_mode || "dark") === "dark")
const wideLogo = computed(() => {
  const d = look.data.value?.data
  return (dark.value && d?.sidebar_logo_dark_url) || d?.sidebar_logo_url || ""
})
const markLogo = computed(() => {
  const d = look.data.value?.data
  return (dark.value && d?.sidebar_mark_dark_url) || d?.sidebar_mark_url || ""
})
const emit = defineEmits<{ navigate: []; toggleCollapse: [] }>()
const route = useRoute()
const { visibility, tenant, session } = useAccess()

// Control plane keeps its plain grouped list.
const groups = computed(() =>
  props.groups
    .map((group) => ({ ...group, items: group.items.map((item) => ({ ...item, state: "show" as const })) }))
    .filter((group) => group.items.length > 0),
)

type Shown = NavItem & { state: "show" | "lock" }
type Entry = { type: "link"; key: string; item: Shown } | { type: "folder"; key: string; label: string; icon: ResolvedEntry["icon"]; items: Shown[] }
const shown = (item: NavItem): Shown | null => {
  const state = visibility(item)
  return state === "hide" ? null : { ...item, state }
}
// Tenant menu: pages on their own and folders; a folder with nothing visible inside disappears.
const entries = computed<Entry[]>(() =>
  (props.menu ?? []).flatMap((entry): Entry[] => {
    if (entry.type === "link") {
      const item = shown(entry.item)
      return item ? [{ type: "link", key: entry.key, item }] : []
    }
    const items = entry.items.flatMap((it) => shown(it) ?? [])
    return items.length ? [{ type: "folder", key: entry.key, label: entry.label, icon: entry.icon, items }] : []
  }),
)

// The menu entry with the longest matching address wins, so /setting/security lights "Bảo mật", not "Cài đặt".
const allPaths = computed(() => entries.value.flatMap((e) => (e.type === "link" ? [e.item.to] : e.items.map((i) => i.to))))
const activePath = computed(() => allPaths.value.filter((p) => route.path === p || route.path.startsWith(`${p}/`)).sort((a, b) => b.length - a.length)[0] ?? "")
function active(path: string) {
  return path === activePath.value
}
const holdsActive = (entry: Entry) => entry.type === "folder" && entry.items.some((item) => active(item.to))

// How folders open: inline (accordion) on the full side rail, as a flyout on the icon rail, as a dropdown on
// the top-bar UIs. The mobile drawer is always the full rail.
const ui = computed(() => mine.value?.ui_system || "astra")
const narrow = ref(false)
onMounted(() => {
  const mq = window.matchMedia("(max-width: 1024px)")
  narrow.value = mq.matches
  mq.addEventListener("change", (e) => (narrow.value = e.matches))
})
const mode = computed<"tree" | "rail" | "bar">(() => {
  if (narrow.value) return "tree"
  if (props.collapsed || ui.value === "executive") return "rail"
  if (ui.value === "bento" || ui.value === "perspective") return "bar"
  return "tree"
})

// Accordion: one folder open at a time. Arriving on a page opens its folder, and it can still be closed.
const openFolder = ref("")
watch(
  () => [route.path, entries.value.length] as const,
  () => {
    const owner = entries.value.find(holdsActive)
    if (owner) openFolder.value = owner.key
  },
  { immediate: true },
)
function toggleFolder(entry: Entry, event: MouseEvent) {
  if (mode.value === "tree") {
    openFolder.value = openFolder.value === entry.key ? "" : entry.key
    return
  }
  if (flyout.value?.key === entry.key) closeFlyout()
  else showFlyout(entry, event.currentTarget as HTMLElement)
}

// Flyout for the icon rail / top bar.
const flyout = ref<{ key: string; label: string; items: Shown[]; top: number; left: number } | null>(null)
let flyoutTimer = 0
function showFlyout(entry: Entry, el: HTMLElement) {
  if (entry.type !== "folder") return
  window.clearTimeout(flyoutTimer)
  const r = el.getBoundingClientRect()
  const below = mode.value === "bar"
  flyout.value = { key: entry.key, label: entry.label, items: entry.items, top: below ? r.bottom + 6 : r.top, left: below ? r.left : r.right + 8 }
}
function hoverFolder(entry: Entry, event: MouseEvent) {
  if (mode.value === "rail") showFlyout(entry, event.currentTarget as HTMLElement)
}
function closeFlyout() {
  window.clearTimeout(flyoutTimer)
  flyout.value = null
}
function leaveSoon() {
  window.clearTimeout(flyoutTimer)
  flyoutTimer = window.setTimeout(() => (flyout.value = null), 180)
}
function stay() {
  window.clearTimeout(flyoutTimer)
}
watch(() => route.path, closeFlyout)
watch(mode, closeFlyout)
function onDocClick(e: MouseEvent) {
  const t = e.target as HTMLElement
  if (flyout.value && !t.closest(".nova-flyout") && !t.closest(".nova-folder")) closeFlyout()
}
onMounted(() => document.addEventListener("click", onDocClick))
onBeforeUnmount(() => {
  document.removeEventListener("click", onDocClick)
  window.clearTimeout(flyoutTimer)
})

// Scrolling over the side rail must not move the page: when the rail can't scroll further, swallow the wheel.
function keepWheel(event: WheelEvent) {
  const el = event.currentTarget as HTMLElement
  const position = getComputedStyle(el).position
  if (position !== "sticky" && position !== "fixed") return
  const down = event.deltaY > 0
  const atTop = el.scrollTop <= 0
  const atBottom = el.scrollTop + el.clientHeight >= el.scrollHeight - 1
  if ((down && atBottom) || (!down && atTop)) event.preventDefault()
}

const title = computed(() => (props.plane === "control" ? "Điều hành" : tenant.context?.tenant?.name || "3RDHub Vietnam"))
const meta = computed(() => session.user?.email || "")
const initial = computed(() => (session.user?.display_name || session.user?.email || "H").slice(0, 1).toUpperCase())
</script>
<template>
  <aside v-if="plane === 'tenant'" id="hub-sidebar" class="nova-sidebar" :class="{ 'nova-sidebar--open': open }" aria-label="Điều hướng 3RDHub Vietnam" @wheel="keepWheel">
    <div class="nova-sidebar__brand">
      <img v-if="!collapsed && wideLogo" :src="wideLogo" alt="" class="nova-sidebar__mark" />
      <img v-else-if="collapsed && markLogo" :src="markLogo" alt="" class="nova-sidebar__mark nova-sidebar__mark--mini" />
      <span v-else-if="!collapsed" class="nova-sidebar__brand-name">{{ brandName }}</span>
      <button type="button" class="nova-sidebar__toggle" :aria-label="collapsed ? 'Mở sidebar' : 'Đóng sidebar'" :aria-expanded="!collapsed" @click="emit('toggleCollapse')">
        <AnimatedIcon :icon="collapsed ? ChevronRight : ChevronLeft" :size="18" :stroke-width="1.75" />
      </button>
      <button type="button" class="nova-sidebar__close" aria-label="Đóng menu" @click="emit('navigate')">
        <AnimatedIcon :icon="open ? X : Menu" :size="18" :stroke-width="1.75" />
      </button>
    </div>
    <nav class="nova-nav nova-sidenav" :class="`nova-sidenav--${mode}`" aria-label="Menu">
      <ul class="nova-nav__list">
        <li v-for="entry in entries" :key="entry.key" :class="{ 'nova-folder-item': entry.type === 'folder' }">
          <template v-if="entry.type === 'link'">
            <NuxtLink
              v-if="entry.item.state === 'show'"
              :to="entry.item.to"
              class="nova-link"
              :title="mode === 'rail' ? entry.item.label : undefined"
              :class="{ 'nova-link--active': active(entry.item.to) }"
              :aria-current="active(entry.item.to) ? 'page' : undefined"
              @click="emit('navigate')"
            >
              <component :is="entry.item.icon" :size="18" class="nova-link__icon" />
              <span class="nova-link__label">{{ entry.item.label }}</span>
            </NuxtLink>
            <span v-else class="nova-link nova-link--locked" :title="`${entry.item.label} không có trong giấy phép này`">
              <component :is="entry.item.icon" :size="18" class="nova-link__icon" />
              <span class="nova-link__label">{{ entry.item.label }}</span>
              <Lock :size="13" />
            </span>
          </template>
          <template v-else>
            <button
              type="button"
              class="nova-link nova-folder"
              :class="{ 'nova-folder--active': holdsActive(entry), 'is-open': mode === 'tree' ? openFolder === entry.key : flyout?.key === entry.key }"
              :aria-expanded="mode === 'tree' ? openFolder === entry.key : flyout?.key === entry.key"
              :title="mode === 'rail' ? entry.label : undefined"
              @click="toggleFolder(entry, $event)"
              @mouseenter="hoverFolder(entry, $event)"
              @mouseleave="mode === 'rail' && leaveSoon()"
            >
              <component :is="entry.icon" :size="18" class="nova-link__icon" />
              <span class="nova-link__label">{{ entry.label }}</span>
              <AnimatedIcon :icon="(mode === 'tree' ? openFolder === entry.key : flyout?.key === entry.key) ? ChevronUp : ChevronDown" :size="15" class="nova-folder__chevron" />
            </button>
            <div v-if="mode === 'tree'" class="nova-folder__body" :class="{ 'is-open': openFolder === entry.key }">
              <ul class="nova-folder__list">
                <li v-for="item in entry.items" :key="item.to">
                  <NuxtLink
                    v-if="item.state === 'show'"
                    :to="item.to"
                    class="nova-link nova-link--child"
                    :class="{ 'nova-link--active': active(item.to) }"
                    :aria-current="active(item.to) ? 'page' : undefined"
                    :tabindex="openFolder === entry.key ? undefined : -1"
                    @click="emit('navigate')"
                  >
                    <component :is="item.icon" :size="16" class="nova-link__icon" />
                    <span class="nova-link__label">{{ item.label }}</span>
                  </NuxtLink>
                  <span v-else class="nova-link nova-link--child nova-link--locked" :title="`${item.label} không có trong giấy phép này`">
                    <component :is="item.icon" :size="16" class="nova-link__icon" />
                    <span class="nova-link__label">{{ item.label }}</span>
                    <Lock :size="12" />
                  </span>
                </li>
              </ul>
            </div>
          </template>
        </li>
      </ul>
    </nav>
    <Teleport to="body">
      <div v-if="flyout" class="nova-flyout" :style="{ top: `${flyout.top}px`, left: `${flyout.left}px` }" role="menu" @mouseenter="stay" @mouseleave="mode === 'rail' && leaveSoon()">
        <p class="nova-flyout__title">{{ flyout.label }}</p>
        <template v-for="item in flyout.items" :key="item.to">
          <NuxtLink v-if="item.state === 'show'" :to="item.to" class="nova-flyout__link" :class="{ 'is-active': active(item.to) }" role="menuitem" @click="closeFlyout(); emit('navigate')">
            <component :is="item.icon" :size="16" />
            <span>{{ item.label }}</span>
          </NuxtLink>
          <span v-else class="nova-flyout__link is-locked" :title="`${item.label} không có trong giấy phép này`"><component :is="item.icon" :size="16" /><span>{{ item.label }}</span><Lock :size="12" /></span>
        </template>
      </div>
    </Teleport>
    <div class="nova-sidebar__spacer" />
  </aside>

  <div v-else class="flex h-full min-h-0 flex-col text-inherit">
    <div class="flex items-center gap-2 px-3 py-3.5" :class="collapsed ? 'lg:justify-center lg:px-2' : ''">
      <span class="grid size-8 shrink-0 place-items-center rounded-md bg-[#3d7ec9] text-[10px] font-semibold tracking-wide text-white">CP</span>
      <span v-if="!collapsed" class="min-w-0">
        <span class="block truncate text-[11px] font-medium text-white/50">3RDVN CONTROL</span>
        <span class="block truncate text-sm font-semibold text-white">{{ title }}</span>
        <span class="block truncate text-[11px] text-white/55">{{ meta }}</span>
      </span>
    </div>
    <nav class="min-h-0 flex-1 overflow-y-auto px-2 pb-4">
      <div v-for="group in groups" :key="group.label" class="mb-3">
        <p v-if="!collapsed" class="px-2 py-1 text-[11px] font-medium text-white/45">{{ group.label }}</p>
        <div class="grid gap-0.5">
          <NuxtLink
            v-for="item in group.items"
            :key="item.to"
            :to="item.to"
            class="flex h-8 items-center gap-2 rounded-md px-2 text-[13px] text-white/75 hover:bg-white/10 hover:text-white"
            :class="active(item.to) ? 'bg-white/15 font-medium text-white' : ''"
            @click="emit('navigate')"
          >
            <component :is="item.icon" :size="15" class="shrink-0 opacity-80" />
            <span v-if="!collapsed" class="truncate">{{ item.label }}</span>
          </NuxtLink>
        </div>
      </div>
    </nav>
  </div>
</template>

<style scoped>
/* The scaled logo must not cover the drawer/rail controls. */
.nova-sidebar__toggle, .nova-sidebar__close { z-index: 5; }
</style>
