<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Bell, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Thông báo in the Đối soát app (owner, 2026-10-31: "Chưa có Thông báo"): the bell in the top bar opens a Power BI
// style pane with the Đối soát notifications only (kind "ds.…", backend ds_notify.go) — never the HUB's order news.
// Opening an item marks it read.
type Note = { id: string; title: string; body: string; link: string; kind: string; created_at: string; read_at: string | null }
const client = useQueryClient()
const open = ref(false)
const shown = ref(30)
const unread = useQuery({ queryKey: ["/api/v1/tenant/notifications/unread"], queryFn: () => api<{ data: { count: number } }>("/api/v1/tenant/notifications/unread?app=doisoat"), refetchInterval: 60_000 })
const list = useQuery({ queryKey: ["/api/v1/tenant/notifications"], queryFn: () => api<{ data: Note[] }>("/api/v1/tenant/notifications?app=doisoat"), enabled: open })
const count = computed(() => unread.data.value?.data.count ?? 0)
const items = computed(() => (list.data.value?.data ?? []).slice(0, shown.value))
const more = computed(() => (list.data.value?.data.length ?? 0) > shown.value)
const when = (iso: string) => new Date(iso).toLocaleString("vi-VN", { hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit" })
const refresh = () => Promise.all(["/api/v1/tenant/notifications", "/api/v1/tenant/notifications/unread"].map((k) => client.invalidateQueries({ queryKey: [k] })))
async function read(n: Note) {
  if (n.link?.startsWith("/bi")) { open.value = false; await navigateTo(n.link) }
  if (n.read_at) return
  try { await api(`/api/v1/tenant/notifications/${n.id}/read`, { method: "POST" }); await refresh() } catch { /* stays unread */ }
}
async function readAll() {
  try { await api("/api/v1/tenant/notifications/read-all?app=doisoat", { method: "POST" }); await refresh() } catch (err) { toast({ tone: "error", title: errorMessage(err, "Không đánh dấu được") }) }
}
watch(open, (v) => { if (v) { shown.value = 30; list.refetch() } })
</script>

<template>
  <button type="button" class="bi-topbtn bn-bell" :aria-label="count ? `Thông báo, ${count} chưa đọc` : 'Thông báo'" title="Thông báo" :aria-expanded="open" @click="open = !open">
    <Bell :size="16" /><span v-if="count" class="bn-dot">{{ count > 99 ? "99+" : count }}</span>
  </button>
  <Teleport to="body">
    <aside v-if="open" class="bn" role="dialog" aria-label="Thông báo">
      <header class="bn__h"><h3>Thông báo</h3><div><button type="button" class="bn__link" :disabled="!count" @click="readAll">Đánh dấu đã đọc tất cả</button><button type="button" class="bn__x" aria-label="Đóng" @click="open = false"><X :size="16" /></button></div></header>
      <div class="bn__body">
        <p v-if="list.isError.value" class="bn__empty">{{ (list.error.value as Error).message }}</p>
        <p v-else-if="list.data.value && !items.length" class="bn__empty">Chưa có thông báo nào.</p>
        <button v-for="n in items" :key="n.id" type="button" class="bn__item" :class="{ 'is-new': !n.read_at }" @click="read(n)">
          <b>{{ n.title }}</b><span v-if="n.body">{{ n.body }}</span><small>{{ when(n.created_at) }}</small>
        </button>
        <button v-if="more" type="button" class="bn__more" @click="shown += 30">Xem thêm</button>
      </div>
    </aside>
  </Teleport>
</template>

<style scoped>
.bn-bell { position: relative; }
.bn-dot { position: absolute; top: 3px; right: 1px; min-width: 16px; height: 16px; padding: 0 4px; border-radius: 8px; background: #F2C811; color: #252423; font: 600 10px/16px "Segoe UI", Arial, sans-serif; text-align: center; }
.bn { position: fixed; top: 48px; right: 0; bottom: 0; z-index: 900; display: flex; flex-direction: column; width: 380px; background: #fff; border-left: 1px solid #E1DFDD; box-shadow: -6.4px 0 14.4px #00000021; color: #252423; font-family: "Segoe UI", "Segoe UI Web (West European)", -apple-system, BlinkMacSystemFont, Roboto, Arial, sans-serif; }
.bn__h { display: flex; align-items: center; justify-content: space-between; padding: 12px 12px 12px 16px; border-bottom: 1px solid #E1DFDD; }
.bn__h h3 { margin: 0; font-size: 18px; font-weight: 600; color: #252423 !important; }
.bn__h > div { display: flex; align-items: center; gap: 4px; }
.bn__link { border: 0; background: none; color: #0F6CBD; font: inherit; font-size: 12px; cursor: pointer; padding: 4px 6px; }
.bn__link:disabled { color: #A19F9D; cursor: default; }
.bn__x { display: grid; place-items: center; width: 28px; height: 28px; border: 0; border-radius: 2px; background: transparent; color: #605E5C; cursor: pointer; }
.bn__x:hover { background: #F3F2F1; }
.bn__body { flex: 1; overflow: auto; }
.bn__empty { margin: 24px 16px; color: #605E5C; font-size: 13px; }
.bn__item { display: grid; gap: 2px; width: 100%; padding: 12px 16px 12px 20px; border: 0; border-bottom: 1px solid #F3F2F1; background: #fff; text-align: left; font: inherit; font-size: 13px; color: #252423; cursor: pointer; position: relative; }
.bn__item:hover { background: #F3F2F1; }
.bn__item.is-new::before { content: ""; position: absolute; left: 8px; top: 18px; width: 6px; height: 6px; border-radius: 50%; background: #118DFF; }
.bn__item b { font-weight: 600; }
.bn__item span { color: #323130; white-space: pre-line; }
.bn__item small { color: #605E5C; font-size: 11px; }
.bn__more { width: 100%; padding: 10px; border: 0; background: none; color: #0F6CBD; font: inherit; font-size: 13px; cursor: pointer; }
</style>
