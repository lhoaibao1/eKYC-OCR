<script setup lang="ts">
import ZaloIcon from "~/components/ui/ZaloIcon.vue"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Bot, CheckCircle2, Copy, ExternalLink, Search } from "lucide-vue-next"
import BrandQR from "~/components/ekyc/BrandQR.vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// A person links their Zalo to receive notifications: get a code here, send it to the bot on Zalo.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type View = { enabled: boolean; linked: boolean; zalo_name?: string; linked_at?: number; bot_name: string; bot_link: string; bot_account?: string; phone?: string }
const client = useQueryClient()
const key = ["/api/v1/tenant/account/zalo"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: View }>("/api/v1/tenant/account/zalo") })
const v = computed(() => query.data.value?.data)
const code = ref("")
const left = ref(0)
let timer = 0
let poll = 0
async function getCode() {
  try {
    const res = await api<{ data: { code: string; expires_in: number } }>("/api/v1/tenant/account/zalo/code", { method: "POST", body: {} })
    code.value = res.data.code
    left.value = res.data.expires_in
    window.clearInterval(timer)
    window.clearInterval(poll)
    timer = window.setInterval(() => { left.value = Math.max(0, left.value - 1); if (!left.value) { code.value = ""; window.clearInterval(timer) } }, 1000)
    // Watch for the link to complete while the code is shown.
    poll = window.setInterval(async () => {
      await query.refetch()
      if (v.value?.linked) { code.value = ""; window.clearInterval(poll); window.clearInterval(timer); toast({ tone: "success", title: "Đã liên kết Zalo" }) }
      if (!code.value) window.clearInterval(poll)
    }, 4000)
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lấy được mã") })
  }
}
// While the guide is open the page notices the link by itself (owner, 2026-10-03: people did not know what to do).
let watchLink = 0
onMounted(() => {
  let rounds = 0
  watchLink = window.setInterval(async () => {
    if (++rounds > 150 || v.value?.linked || document.hidden) { if (v.value?.linked || rounds > 150) window.clearInterval(watchLink); return }
    const before = v.value?.linked
    await query.refetch()
    if (!before && v.value?.linked) toast({ tone: "success", title: "Đã liên kết Zalo" })
  }, 4000)
})
onBeforeUnmount(() => { window.clearInterval(timer); window.clearInterval(poll); window.clearInterval(watchLink) })
async function copy(text = code.value, what = "mã") {
  try { await navigator.clipboard.writeText(text); toast({ tone: "success", title: `Đã chép ${what}` }) } catch { /* shown on screen anyway */ }
}
async function unlink() {
  if (!(await askConfirm({ kind: "danger", title: "Hủy liên kết Zalo? Bạn sẽ không nhận thông báo qua Zalo nữa.", ok: "Hủy liên kết" }))) return
  client.setQueryData(key, await api<{ data: View }>("/api/v1/tenant/account/zalo", { method: "DELETE" }))
}
const testing = ref(false)
async function test() {
  testing.value = true
  try {
    await api("/api/v1/tenant/account/zalo/test", { method: "POST", body: {} })
    toast({ tone: "success", title: "Đã gửi tin thử — mở Zalo để xem" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Chưa gửi được") })
  } finally {
    testing.value = false
  }
}
const phone = usePhone() // concept M5 (2026-10-11)
const mmss = computed(() => `${Math.floor(left.value / 60)}:${String(left.value % 60).padStart(2, "0")}`)
</script>
<template>
  <div :class="phone ? 'mx-page' : 'grid gap-4'">
    <MxHero v-if="phone" title="Thông báo Zalo" sub="Nhận thông báo qua bot Zalo" fallback="/account" />
    <template v-else>
      <PageHeader eyebrow="Tài khoản" title="Thông báo Zalo" description="Liên kết Zalo để nhận thông báo của hệ thống qua bot." />
      <AccountNav />
    </template>
    <div :class="phone ? 'mx-body' : 'contents'">
    <section v-if="phone && v && v.enabled" class="mx-card">
      <div class="mx-status"><span class="zl__logo"><ZaloIcon :size="46" /></span><div><b>{{ v.linked ? "Đã liên kết" : "Chưa liên kết" }}</b><small>{{ v.linked ? `Zalo ${v.zalo_name || "của bạn"}` : "Làm 3 bước dưới, khoảng 1 phút" }}</small></div></div>
    </section>
    <section :class="phone ? 'mx-card zl' : 'nova-card zl'">
      <p v-if="!v" class="zl__muted" />
      <p v-else-if="!v.enabled" class="zl__muted">Hệ thống chưa bật Zalo Bot. Liên hệ quản trị viên.</p>
      <template v-else-if="v.linked">
        <p class="zl__ok"><CheckCircle2 :size="18" /> Đã liên kết với Zalo <b>{{ v.zalo_name || "của bạn" }}</b>.</p>
        <div class="zl__row">
          <Button type="button" :disabled="testing" @click="test">Gửi tin thử</Button>
          <Button type="button" variant="outline" @click="unlink">Hủy liên kết</Button>
        </div>
      </template>
      <template v-else>
        <h2><Bot :size="18" /> Kết nối Zalo để nhận thông báo</h2>
        <p class="zl__muted">Bot của hệ thống báo cho bạn qua Zalo khi có đơn mới, đơn được duyệt, hoa hồng và thanh toán. Làm 3 bước, khoảng 1 phút.</p>
        <ol class="zl__steps">
          <li>
            <b>Mở bot “{{ v.bot_name || "của hệ thống" }}” trên Zalo</b>
            <div v-if="v.bot_link" class="zl__open">
              <a :href="v.bot_link" target="_blank" rel="noopener" class="zl__btn"><Bot :size="16" /> Mở bot trên Zalo <ExternalLink :size="14" /></a>
              <div v-if="!phone" class="zl__qr">
                <BrandQR :text="v.bot_link" :size="150" />
                <small>Đang dùng máy tính? Mở Zalo trên điện thoại, bấm biểu tượng quét QR ở góc trên rồi quét mã này.</small>
              </div>
            </div>
            <p v-else class="zl__hint"><Search :size="14" /> Mở Zalo, gõ <b>{{ v.bot_name }}</b><template v-if="v.bot_account"> (hoặc <code>{{ v.bot_account }}</code>)</template> vào ô Tìm kiếm, chọn tài khoản có nhãn Bot, rồi bấm Nhắn tin.</p>
          </li>
          <li>
            <b>Nhắn cho bot số điện thoại bạn đã đăng ký</b>
            <div v-if="v.phone" class="zl__code zl__code--phone">
              <code>{{ v.phone }}</code>
              <button type="button" aria-label="Chép số điện thoại" @click="copy(v.phone, 'số điện thoại')"><Copy :size="16" /></button>
            </div>
            <p class="zl__hint">Nếu bạn đã định danh, bot hỏi thêm 4 số cuối CCCD để xác minh đúng người.</p>
          </li>
          <li><b>Bot trả lời “Đã liên kết” là xong.</b> Trang này tự cập nhật, không cần tải lại.</li>
        </ol>
        <details class="zl__alt">
          <summary>Không nhắn được bằng số điện thoại? Dùng mã liên kết</summary>
          <p class="zl__muted">Lấy mã bên dưới rồi gửi nguyên mã đó cho bot (mã dùng trong 15 phút).</p>
          <div v-if="code" class="zl__code">
            <code>{{ code }}</code>
            <button type="button" aria-label="Chép mã" @click="copy()"><Copy :size="16" /></button>
            <span>Còn {{ mmss }}</span>
          </div>
          <div class="zl__row"><Button type="button" variant="outline" @click="getCode">{{ code ? "Lấy mã khác" : "Lấy mã liên kết" }}</Button></div>
        </details>
        <p class="zl__muted zl__small">Zalo chỉ cho bot nhắn tới người đã nhắn bot trước, nên bạn cần nhắn bot một lần.</p>
      </template>
    </section>
    </div>
  </div>
</template>
<style scoped>
.zl { display: grid; gap: 14px; }
.contents { display: contents; }
.zl__logo { background: none !important; }
.zl h2 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 1.05rem; color: inherit; }
.zl :deep(svg) { display: inline-block !important; }
.zl__muted { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); }
.zl__ok { display: flex; align-items: center; gap: 8px; margin: 0; color: #15803d; }
.zl__row { display: flex; flex-wrap: wrap; gap: 8px; }
.zl__steps { margin: 0; padding-left: 22px; display: grid; gap: 16px; line-height: 1.5; }
.zl__steps { list-style: none !important; counter-reset: zstep; padding-left: 0 !important; }
.zl__steps > li { position: relative; padding-left: 40px; counter-increment: zstep; }
.zl__steps > li::before { content: counter(zstep); position: absolute; left: 0; top: -2px; display: grid; place-items: center; width: 28px; height: 28px; border-radius: 999px; background: var(--hub-accent, #6d4aff); color: #fff; font-weight: 700; font-size: .9rem; }
.zl__steps li > b { display: block; margin-bottom: 6px; }
.zl__open { display: flex; flex-wrap: wrap; align-items: center; gap: 16px; }
.zl__btn { display: inline-flex; align-items: center; gap: 8px; padding: 10px 18px; border-radius: 999px; background: #0068ff; color: #fff !important; font-weight: 600; text-decoration: none; }
.zl__btn:hover { background: #0057d6; }
.zl__qr { display: flex; align-items: center; gap: 12px; max-width: 360px; }
.zl__qr small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .8rem; }
.zl__hint { display: block; margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; }
.zl__hint code { font-size: .85rem; }
.zl__alt { padding: 12px 14px; border: 1px dashed var(--color-border-default); border-radius: 12px; }
.zl__alt summary { cursor: pointer; font-weight: 600; font-size: .9rem; }
.zl__alt > * + * { margin-top: 10px; }
.zl__small { font-size: .8rem; }
.zl__code--phone code { font-size: 1.2rem; }
@media (max-width: 640px) { .zl__qr { display: none; } }
.zl__code { display: flex; align-items: center; gap: 10px; }
.zl__code code { padding: 8px 16px; border-radius: 10px; font-size: 1.5rem; letter-spacing: .12em; font-weight: 700; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); }
.zl__code button { display: grid; place-items: center; width: 36px; height: 36px; border: 1px solid var(--color-border-default); border-radius: 8px; background: transparent; color: inherit; cursor: pointer; }
.zl__code span { color: var(--hub-muted, var(--color-body-subtle)); font-size: .86rem; }
</style>
