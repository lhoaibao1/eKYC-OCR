<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Search } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import BiPager from "~/components/bi/BiPager.vue"
import BiSelect from "~/components/bi/BiSelect.vue"

// Nhật ký (owner, 2026-11-18: "trong Bi thêm tính năng check log như vậy đi chứ mỗi lần hỏi là k biết gì luôn và lịch
// sử truyền log postback"). GET /api/v1/tenant/reconcile/logs — what each click arrived with, postbacks sent to
// Partners and postbacks received from partners. Admin of the whole unit only (raw bodies can hold customer data).
const props = defineProps<{ campaigns: { code: string; name: string }[] }>()
type Kind = "clicks" | "out" | "in"
type Row = Record<string, unknown>
const TABS: [Kind, string, string][] = [
  ["clicks", "Lượt click", "Mã link, mã click, giá trị sub / s1, mã đơn, IP…"],
  ["out", "Postback gửi đối tác", "Mã đơn, click id, tên postback, lỗi…"],
  ["in", "Postback nhận về", "Mã đơn, click id, chiến dịch, lỗi…"],
]
const kind = ref<Kind>("clicks")
const typed = ref("")
const q = ref("")
const from = ref("")
const to = ref("")
// Khung giờ (owner, 2026-11-24: "Thiếu khung giờ"): a time on either end; a time with no day means today.
const fromTime = ref("")
const toTime = ref("")
const today = () => new Date(Date.now() + 7 * 3600e3).toISOString().slice(0, 10)
const at = (d: string, t: string) => (t ? `${d || today()}T${t}` : d)
// Chiến dịch / Thành viên (owner, 2026-11-24: "nhật ký … k có bộ lọc? Rồi tìm chiến dịch kiểu gì, publisher kiểu gì")
const campaign = ref("")
const publisher = ref("")
const pubs = useQuery({ queryKey: ["/api/v1/tenant/reconcile/publishers"], queryFn: () => api<{ data: { id: string; name: string; code?: string }[] }>("/api/v1/tenant/reconcile/publishers") })
const campOptions = computed(() => props.campaigns.map((c) => ({ value: c.code, label: `${c.code} — ${c.name}` })))
const pubOptions = computed(() => (pubs.data.value?.data ?? []).map((p) => ({ value: p.id, label: p.code ? `${p.name} · ${p.code}` : p.name })))
const page = ref(1)
const size = ref(50)
const open = ref<number | null>(null)
watch([kind, q, from, to, fromTime, toTime, size, campaign, publisher], () => { page.value = 1; open.value = null })
watch(page, () => { open.value = null })
const path = computed(() => `/api/v1/tenant/reconcile/logs?${new URLSearchParams({ kind: kind.value, q: q.value, from: at(from.value, fromTime.value), to: at(to.value, toTime.value), campaign: campaign.value, publisher: kind.value === "in" ? "" : publisher.value, page: String(page.value), size: String(size.value) })}`)
const res = useQuery({ queryKey: [path], queryFn: () => api<{ data: { items: Row[]; total: number } }>(path.value) })
const items = computed(() => res.data.value?.data.items ?? [])
const total = computed(() => res.data.value?.data.total ?? 0)
const when = (v: unknown) => (v ? new Date(String(v)).toLocaleString("vi-VN", { hour12: false }) : "—")
const text = (v: unknown) => (v === undefined || v === null || v === "" ? "—" : String(v))
const subs = (r: Row) => ["sub1", "sub2", "sub3", "sub4", "sub5"].map((k) => (r[k] ? `${k}=${r[k]}` : "")).filter(Boolean).join(" · ") || "—"
const utms = (r: Row) => ["utm_source", "utm_medium", "utm_campaign", "utm_content", "utm_term"].map((k) => (r[k] ? `${k.slice(4)}=${r[k]}` : "")).filter(Boolean).join(" · ") || "—"
const tone = (r: Row) => {
  if (kind.value === "out") return r.state === "Đã gửi" ? "ok" : r.state === "Chờ gửi" ? "" : "bad"
  if (kind.value === "in") return r.result === "accepted" ? "ok" : r.result === "test" ? "" : "bad"
  return r.order ? "ok" : ""
}
const RESULT: Record<string, string> = { accepted: "Đã nhận", rejected: "Từ chối", conflict: "Xung đột", test: "Thử" }
const cols = computed(() => ({ clicks: 8, out: 8, in: 5 })[kind.value])
function search() { q.value = typed.value.trim() }
</script>

<template>
  <div class="bi-page">
    <section class="lg__panel">
      <h5>Nhật ký</h5>
      <nav class="lg__tabs" aria-label="Loại nhật ký">
        <button v-for="t in TABS" :key="t[0]" type="button" :aria-pressed="kind === t[0]" @click="kind = t[0]">{{ t[1] }}</button>
      </nav>
      <form class="lg__form" role="search" @submit.prevent="search">
        <label class="lg__q"><span>Tìm</span>
          <span class="lg__box"><Search :size="16" /><input v-model="typed" maxlength="200" :placeholder="TABS.find((t) => t[0] === kind)?.[2]" aria-label="Tìm trong nhật ký" /></span>
        </label>
        <label class="lg__sel"><span>Chiến dịch</span><BiSelect v-model="campaign" label="Chiến dịch" clearable placeholder="Mọi chiến dịch" :options="campOptions" /></label>
        <label v-if="kind !== 'in'" class="lg__sel"><span>Thành viên</span><BiSelect v-model="publisher" label="Thành viên" clearable placeholder="Mọi thành viên" :options="pubOptions" /></label>
        <label><span>Từ (ngày, giờ)</span><span class="lg__when"><input v-model="from" type="date" class="lg__date" aria-label="Từ ngày" /><input v-model="fromTime" type="time" class="lg__date" aria-label="Từ giờ" /></span></label>
        <label><span>Đến (ngày, giờ)</span><span class="lg__when"><input v-model="to" type="date" class="lg__date" aria-label="Đến ngày" /><input v-model="toTime" type="time" class="lg__date" aria-label="Đến giờ" /></span></label>
        <button type="submit" class="pay-btn">Tìm</button>
        <button v-if="q || from || to || fromTime || toTime || campaign || publisher" type="button" class="ghost-btn" @click="typed = ''; q = ''; from = ''; to = ''; fromTime = ''; toTime = ''; campaign = ''; publisher = ''">Xóa</button>
      </form>
      <p class="lg__hint">
        <template v-if="kind === 'clicks'">Mỗi lượt bấm link: đối tác gửi kèm gì (tham số gốc), HUB lưu thành sub / UTM nào, chuyển khách tới đâu, có ra đơn không. Tham số gốc chỉ có từ ngày 18/11/2026.</template>
        <template v-else-if="kind === 'out'">Postback HUB gửi cho đối tác (Tích hợp API): link đã gọi, mã HTTP, đối tác trả lời gì, số lần thử. Đối tác trả 200 nhưng báo lỗi được tính là lỗi và gửi lại.</template>
        <template v-else>Postback đối tác gửi về HUB: nội dung gốc, cách HUB đọc và kết quả.</template>
        Bấm một dòng để xem đầy đủ.
      </p>
    </section>

    <section class="lg__panel">
      <h5>Kết quả · {{ total.toLocaleString("vi-VN") }}</h5>
      <p v-if="res.isError.value" class="bi-notice is-error lg__pad" role="alert">{{ (res.error.value as Error).message }}</p>
      <p v-else-if="res.data.value && !items.length" class="lg__empty">Không có dòng nào khớp.</p>
      <div v-else class="lg__scroll">
        <table class="lg__table">
          <thead>
            <tr v-if="kind === 'clicks'"><th>Lúc</th><th>Link</th><th>Mã click</th><th>Tham số gốc</th><th>Sub</th><th>Chiến dịch</th><th>Thành viên</th><th>Đơn</th></tr>
            <tr v-else-if="kind === 'out'"><th>Lúc tạo</th><th>Postback</th><th>Mã đơn</th><th>Trạng thái đơn</th><th>Tình trạng gửi</th><th class="n">HTTP</th><th>Đối tác trả lời</th><th class="n">Lần thử</th></tr>
            <tr v-else><th>Lúc nhận</th><th>Chiến dịch</th><th>Kết quả</th><th>Lỗi</th><th>Nội dung gốc</th></tr>
          </thead>
          <tbody>
            <template v-for="(r, i) in items" :key="i">
              <tr tabindex="0" :class="{ 'is-open': open === i }" @click="open = open === i ? null : i" @keydown.enter="open = open === i ? null : i">
                <template v-if="kind === 'clicks'">
                  <td>{{ when(r.at) }}</td>
                  <td>{{ text(r.link_name || r.link_code) }}</td>
                  <td class="is-code">{{ text(r.click_id) }}</td>
                  <td class="is-wrap is-code">{{ text(r.raw_query) }}</td>
                  <td class="is-wrap">{{ subs(r) }}</td>
                  <td>{{ text(r.campaign) }}</td>
                  <td>{{ text(r.publisher) }}</td>
                  <td><span v-if="r.order" class="lg__chip is-ok">{{ r.order }} · {{ r.order_status }}</span><template v-else>—</template></td>
                </template>
                <template v-else-if="kind === 'out'">
                  <td>{{ when(r.at) }}</td>
                  <td>{{ text(r.postback) }}<small v-if="r.partner"> · {{ r.partner }}</small></td>
                  <td class="is-code">{{ text(r.order) }}</td>
                  <td>{{ text(r.status) }} · {{ text(r.event) }}</td>
                  <td><span class="lg__chip" :class="`is-${tone(r)}`">{{ r.state }}</span></td>
                  <td class="n">{{ r.http_status || "—" }}</td>
                  <td class="is-wrap is-code">{{ text(r.error || r.response) }}</td>
                  <td class="n">{{ r.attempts }}</td>
                </template>
                <template v-else>
                  <td>{{ when(r.at) }}</td>
                  <td>{{ text(r.campaign) }}</td>
                  <td><span class="lg__chip" :class="`is-${tone(r)}`">{{ RESULT[String(r.result)] || r.result }}</span></td>
                  <td class="is-wrap">{{ text(r.error) }}</td>
                  <td class="is-wrap is-code">{{ String(r.raw || "").slice(0, 160) || "—" }}</td>
                </template>
              </tr>
              <tr v-if="open === i" class="lg__detail">
                <td :colspan="cols">
                  <dl v-if="kind === 'clicks'">
                    <dt>Tham số gốc</dt><dd class="is-code">{{ text(r.raw_query) }}</dd>
                    <dt>Sub đã lưu</dt><dd class="is-code">{{ subs(r) }}</dd>
                    <dt>UTM đã lưu</dt><dd class="is-code">{{ utms(r) }}</dd>
                    <dt>Link</dt><dd>{{ text(r.link_name) }} · mã {{ text(r.link_code) }}</dd>
                    <dt>Chuyển khách tới</dt><dd class="is-code">{{ text(r.destination) }}</dd>
                    <dt>Trang dẫn tới</dt><dd class="is-code">{{ text(r.referer) }}</dd>
                    <dt>IP · thiết bị</dt><dd>{{ text(r.ip) }} · {{ text(r.device) }}</dd>
                    <dt>Trình duyệt</dt><dd class="is-code">{{ text(r.user_agent) }}</dd>
                  </dl>
                  <dl v-else-if="kind === 'out'">
                    <dt>Link đã gọi</dt><dd class="is-code">{{ r.method }} {{ text(r.url) }}</dd>
                    <dt>Đối tác trả lời</dt><dd class="is-code">{{ text(r.response) }}</dd>
                    <dt>Lỗi</dt><dd>{{ text(r.error) }}</dd>
                    <dt>Gửi lúc</dt><dd>{{ when(r.sent_at) }}</dd>
                    <dt v-if="r.next_at">Thử lại lúc</dt><dd v-if="r.next_at">{{ when(r.next_at) }}</dd>
                  </dl>
                  <dl v-else>
                    <dt>Chiến dịch</dt><dd>{{ text(r.campaign_name) }}</dd>
                    <dt>Nội dung gốc</dt><dd class="is-code">{{ text(r.raw) }}</dd>
                    <dt>HUB đọc được</dt><dd class="is-code">{{ text(r.normalized) }}</dd>
                    <dt>Lỗi</dt><dd>{{ text(r.error) }}</dd>
                  </dl>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
      <BiPager v-model:page="page" v-model:size="size" :total="total" label="dòng" />
    </section>
  </div>
</template>

<style scoped>
.lg__panel { min-width: 0; background: #fff; border: 1px solid #E1DFDD; margin-bottom: 12px; font-size: 13px; color: #252423; }
.lg__panel > h5 { margin: 0; padding: 8px 16px; background: #F3F2F1; border-bottom: 1px solid #E1DFDD; font-size: 12px; font-weight: 600; letter-spacing: .4px; text-transform: uppercase; color: #323130; }
.lg__tabs { display: flex; gap: 0; padding: 0 16px; border-bottom: 1px solid #EDEBE9; }
.lg__tabs button { padding: 10px 14px; border: 0; border-bottom: 2px solid transparent; background: none; font: inherit; font-weight: 600; color: #605E5C; cursor: pointer; }
.lg__tabs button[aria-pressed="true"] { color: #252423; border-bottom-color: #F2C811; }
.lg__form { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 10px 12px; padding: 14px 16px 4px; }
.lg__form label { display: grid; gap: 4px; }
.lg__form label > span:first-child { font-size: 12px; color: #605E5C; }
.lg__sel { width: 240px; }
.lg__q { flex: 1; min-width: 240px; max-width: 520px; }
.lg__box { display: flex; align-items: center; gap: 8px; height: 32px; padding: 0 10px; border: 1px solid #8A8886; border-radius: 2px; background: #fff; color: #605E5C; }
.lg__box:focus-within { border-color: #118DFF; box-shadow: 0 0 0 1px #118DFF; }
.lg__box input { flex: 1; min-width: 0; height: 100%; border: 0 !important; outline: 0; background: transparent; font: 14px ui-monospace, Consolas, monospace; color: #252423; box-shadow: none !important; }
.lg__when { display: flex; gap: 4px; }
.lg__date { height: 32px; padding: 0 8px; border: 1px solid #8A8886; border-radius: 2px; font: inherit; }
.lg__hint { margin: 6px 16px 12px; font-size: 12px; color: #605E5C; }
.lg__pad { margin: 10px 16px; }
.lg__empty { margin: 0; padding: 16px; color: #8A8886; }
.lg__scroll { overflow-x: auto; }
.lg__table { width: 100%; border-collapse: collapse; }
.lg__table th, .lg__table td { padding: 8px 12px !important; border: 0 !important; border-bottom: 1px solid #EDEBE9 !important; text-align: left; white-space: nowrap; vertical-align: top; height: auto !important; }
.lg__table th { background: #FAF9F8 !important; color: #605E5C !important; font-size: 12px; font-weight: 600; }
.lg__table td.is-wrap { white-space: normal; word-break: break-all; min-width: 180px; max-width: 360px; }
.lg__table .is-code, .lg__detail .is-code { font-family: ui-monospace, Consolas, monospace; font-size: 12px; }
.lg__table .n { text-align: right; font-variant-numeric: tabular-nums; }
.lg__table tbody tr { cursor: pointer; }
.lg__table tbody tr:hover, .lg__table tbody tr.is-open { background: #EFF6FC; }
.lg__table small { color: #605E5C; }
.lg__detail td { background: #FAF9F8; cursor: default; white-space: normal !important; }
.lg__detail dl { display: grid; grid-template-columns: 150px 1fr; gap: 6px 12px; margin: 4px 0; }
.lg__detail dt { color: #605E5C; font-size: 12px; }
.lg__detail dd { margin: 0; word-break: break-all; }
.lg__chip { padding: 2px 8px; border-radius: 3px; font-size: 12px; font-weight: 600; background: #FFF4CE; color: #8A5300; }
.lg__chip.is-ok { background: #DFF6DD; color: #107C10; }
.lg__chip.is-bad { background: #FDE7E9; color: #A4262C; }
.lg__chip.is- { background: #F3F2F1; color: #605E5C; }
</style>
