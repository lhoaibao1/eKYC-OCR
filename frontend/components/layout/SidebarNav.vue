<script setup lang="ts">
import { Lock } from "lucide-vue-next"
import type { NavGroup } from "~/lib/navigation"
import { planLabel, statusLabel } from "~/lib/copy"

const props = defineProps<{ groups: NavGroup[]; collapsed?: boolean; plane: "tenant" | "control" }>()
const emit = defineEmits<{ navigate: [] }>()
const route = useRoute()
const { visibility, tenant, session } = useAccess()

const groups = computed(() =>
  props.groups
    .map((group) => ({
      ...group,
      items: group.items
        .map((item) => ({ ...item, state: props.plane === "control" ? ("show" as const) : visibility(item) }))
        .filter((item) => item.state !== "hide"),
    }))
    .filter((group) => group.items.length > 0),
)

function active(path: string) {
  return route.path === path || route.path.startsWith(`${path}/`)
}
const title = computed(() => (props.plane === "control" ? "Điều hành" : tenant.context?.tenant?.name || "Doanh nghiệp"))
const meta = computed(() => {
  if (props.plane === "control") return session.platformRole === "owner" ? "Chủ nền tảng" : session.platformRole || "điều hành"
  const license = tenant.context?.license
  return license?.plan_code ? `${planLabel(license.plan_code)} · ${statusLabel(license.effective_status || "")}` : "Chưa có giấy phép"
})
</script>
<template>
  <div class="flex h-full min-h-0 flex-col text-inherit">
    <div class="flex items-center gap-2 px-3 py-3.5" :class="collapsed ? 'lg:justify-center lg:px-2' : ''">
      <span class="grid size-8 shrink-0 place-items-center rounded-md text-[10px] font-semibold tracking-wide text-white" :class="plane === 'control' ? 'bg-[#3d7ec9]' : 'bg-[#1f8a70]'">
        {{ plane === "control" ? "CP" : "AN" }}
      </span>
      <span v-if="!collapsed" class="min-w-0">
        <span class="block truncate text-[11px] font-medium text-white/50">{{ plane === "control" ? "Điều hành SaaS" : "Mạng affiliate" }}</span>
        <span class="block truncate text-sm font-semibold text-white">{{ title }}</span>
        <span class="block truncate text-[11px] text-white/55">{{ meta }}</span>
      </span>
    </div>
    <nav class="min-h-0 flex-1 overflow-y-auto px-2 pb-4">
      <div v-for="group in groups" :key="group.label" class="mb-3">
        <p v-if="!collapsed" class="px-2 py-1 text-[11px] font-medium text-white/45">{{ group.label }}</p>
        <div class="grid gap-0.5">
          <template v-for="item in group.items" :key="item.to">
            <Tooltip v-if="collapsed">
              <TooltipTrigger>
                <NuxtLink
                  v-if="item.state === 'show'"
                  :to="item.to"
                  class="grid h-8 place-items-center rounded-md text-white/70 hover:bg-white/10 hover:text-white"
                  :class="active(item.to) ? 'bg-white/15 text-white' : ''"
                  :aria-current="active(item.to) ? 'page' : undefined"
                  :aria-label="item.label"
                  @click="emit('navigate')"
                >
                  <component :is="item.icon" :size="16" />
                </NuxtLink>
                <span v-else class="grid h-8 place-items-center text-white/35" :aria-label="`${item.label}, chưa có trong giấy phép`"><Lock :size="16" /></span>
              </TooltipTrigger>
              <TooltipContent>{{ item.state === "locked" ? `${item.label} không có trong giấy phép này` : item.label }}</TooltipContent>
            </Tooltip>
            <NuxtLink
              v-else-if="item.state === 'show'"
              :to="item.to"
              class="flex h-8 items-center gap-2 rounded-md px-2 text-[13px] text-white/75 hover:bg-white/10 hover:text-white"
              :class="active(item.to) ? 'bg-white/15 font-medium text-white shadow-[inset_2px_0_0_currentColor]' : ''"
              :aria-current="active(item.to) ? 'page' : undefined"
              @click="emit('navigate')"
            >
              <component :is="item.icon" :size="15" class="shrink-0 opacity-80" />
              <span class="truncate">{{ item.label }}</span>
            </NuxtLink>
            <span v-else class="flex h-8 items-center gap-2 rounded-md px-2 text-[13px] text-white/35" :title="`${item.label} không có trong giấy phép này`">
              <component :is="item.icon" :size="15" class="shrink-0" />
              <span class="min-w-0 flex-1 truncate">{{ item.label }}</span>
              <Lock :size="13" />
            </span>
          </template>
        </div>
      </div>
    </nav>
  </div>
</template>
