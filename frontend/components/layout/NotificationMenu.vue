<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { formatDistanceToNowStrict } from "date-fns"
import { vi } from "date-fns/locale"
import { Bell } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { moduleLabel } from "~/lib/copy"
import { inboxCategories, inboxCategory, inboxKey, useInboxActions, useUnread, type InboxCategory, type InboxItem } from "~/composables/useInbox"

// Top-bar bell (desktop): the unread number and the newest notifications; tapping one opens what it is about.
const route = useRoute()
const locked = computed(() => (typeof route.query.locked === "string" ? route.query.locked : ""))
const unread = useUnread()
const list = useQuery({ queryKey: inboxKey, queryFn: () => api<{ data: InboxItem[] }>("/api/v1/tenant/notifications") })
// Tabs (owner, 2026-10-26: "thông báo trên desktop chưa được chia tab, Đơn hàng, Hệ thống, Ví").
const cat = ref<InboxCategory | "">("")
const all = computed(() => list.data.value?.data ?? [])
const tabs = computed(() => inboxCategories.map(([key, label]) => ({ key, label, n: all.value.filter((x) => !x.read_at && (!key || inboxCategory(x.kind) === key)).length })))
const latest = computed(() => all.value.filter((x) => !cat.value || inboxCategory(x.kind) === cat.value).slice(0, 30))
const { open, readAll } = useInboxActions()
const ago = (iso: string) => {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? "" : formatDistanceToNowStrict(d, { addSuffix: true, locale: vi })
}
</script>
<template>
  <DropdownMenu>
    <DropdownMenuTrigger>
      <Button variant="ghost" size="icon" type="button" class="hub-press nm__btn" :aria-label="unread ? `Thông báo, ${unread} chưa đọc` : 'Thông báo'">
        <Bell :size="16" />
        <b v-if="unread" class="nm__count">{{ unread > 99 ? "99+" : unread }}</b>
      </Button>
    </DropdownMenuTrigger>
    <!-- A fixed box (owner, 2026-10-26: "làm gọn lại, cố định chứ k có nhảy tùm lum"): same width and height whatever
         the tab or how many there are; the list scrolls inside. -->
    <DropdownMenuContent class="nm__menu">
      <div class="nm__head"><b>Thông báo</b><button v-if="unread" type="button" class="nm__readall" @click.stop.prevent="readAll">Đọc hết</button></div>
      <p v-if="locked" class="px-2 py-1.5 text-sm">{{ moduleLabel(locked) }} không có trong giấy phép này.</p>
      <template v-else>
        <div class="nm__tabs" role="tablist" @keydown.stop>
          <button v-for="t in tabs" :key="t.key" type="button" role="tab" :aria-selected="cat === t.key" @click.stop.prevent="cat = t.key">{{ t.label }}<b v-if="t.n">{{ t.n }}</b></button>
        </div>
        <div class="nm__list">
          <DropdownMenuItem v-for="n in latest" :key="n.id" class="nm__item" :class="{ 'nm__item--new': !n.read_at }" @select="open(n)">
            <span class="nm__line"><i v-if="!n.read_at" class="nm__dot" /><span class="nm__title">{{ n.title }}</span><span class="nm__time">{{ ago(n.created_at) }}</span></span>
            <span class="nm__body">{{ n.body }}</span>
          </DropdownMenuItem>
          <p v-if="!latest.length" class="nm__empty">{{ cat ? "Không có thông báo nào ở mục này." : "Chưa có thông báo." }}</p>
        </div>
        <DropdownMenuItem class="nm__all" @select="navigateTo('/notifications')">Xem tất cả</DropdownMenuItem>
      </template>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
<style scoped>
.nm__btn { position: relative; }
.nm__count { position: absolute; top: 0; right: 0; min-width: 17px; height: 17px; padding: 0 4px; border-radius: 999px; display: grid; place-items: center; font-size: 10px; font-weight: 800; line-height: 1; color: #fff; background: #ef4444; }
.nm__head { display: flex; align-items: center; justify-content: space-between; height: 44px; padding: 0 14px; border-bottom: 1px solid var(--hub-line, #e5e7eb); }
.nm__head b { font-size: 14px; }
.nm__readall { border: 0; background: none; padding: 0; color: var(--hub-accent, #1557d4); font: inherit; font-size: 12.5px; font-weight: 600; cursor: pointer; }
.nm__tabs { display: flex; gap: 3px; height: 44px; align-items: center; justify-content: space-between; padding: 0 8px; overflow-x: auto; scrollbar-width: none; flex: none; }
.nm__tabs::-webkit-scrollbar { display: none; }
.nm__tabs button { display: inline-flex; align-items: center; gap: 3px; flex: none; height: 28px; padding: 0 8px; border: 1px solid var(--hub-line, #e5e7eb); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: 11.5px; font-weight: 600; cursor: pointer; }
.nm__tabs button[aria-selected="true"] { background: var(--hub-accent, #1557d4) !important; border-color: transparent; color: #fff !important; }
.nm__tabs b { min-width: 16px; padding: 0 4px; border-radius: 999px; background: #ef4444; color: #fff; font-size: 10px; line-height: 16px; text-align: center; }
.nm__list { height: 360px; overflow-y: auto; overscroll-behavior: contain; border-top: 1px solid var(--hub-line, #e5e7eb); padding: 4px; }
.nm__item { display: grid !important; gap: 2px; padding: 8px 10px !important; border-radius: 10px; white-space: normal; }
.nm__item--new { background: color-mix(in srgb, var(--hub-accent, #1557d4) 7%, transparent); }
.nm__line { display: flex; align-items: center; gap: 6px; min-width: 0; }
.nm__dot { flex: none; width: 7px; height: 7px; border-radius: 50%; background: var(--hub-accent, #1557d4); }
.nm__title { flex: 1; min-width: 0; font-weight: 700; font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nm__time { flex: none; font-size: 11px; opacity: .6; }
.nm__body { font-size: 12.5px; opacity: .8; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nm__empty { margin: 0; padding: 40px 16px; text-align: center; font-size: 13px; opacity: .65; }
.nm__all { justify-content: center; height: 42px; border-radius: 0 !important; border-top: 1px solid var(--hub-line, #e5e7eb); font-weight: 600; color: var(--hub-accent, #1557d4); }
</style>
<style>
/* The box itself is teleported out of this component, so its size lives here, unscoped. */
.nm__menu { width: 380px !important; max-width: calc(100vw - 24px); padding: 0 !important; overflow: hidden; display: flex; flex-direction: column; }
</style>
