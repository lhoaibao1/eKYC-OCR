<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import type { Component } from "vue"
import { Banknote, Bot, Megaphone, Send, Share2, Columns3, Globe, ListChecks, TableProperties, FileText, ScanFace, KeyRound, LayoutList, Mail, Palette, Paintbrush, ShieldCheck, UserPlus, UserRound } from "lucide-vue-next"
import { api } from "~/lib/api/client"

// Settings hub: one square tile per area, grouped. Each tile opens its own page.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { can } = useAccess()

const providers = useQuery({
  queryKey: ["/api/v1/auth/oauth/providers"],
  queryFn: () => api<{ data: { google: boolean; microsoft: boolean } }>("/api/v1/auth/oauth/providers"),
  staleTime: 60_000,
})
const signup = useQuery({
  queryKey: ["/api/v1/auth/signup"],
  queryFn: () => api<{ data: { enabled: boolean } }>("/api/v1/auth/signup"),
  staleTime: 60_000,
})

type Tile = { to: string; icon: Component; title: string; text: string; tone: string; status?: { on: boolean; text: string } | null; show?: boolean }
const signInStatus = computed(() => {
  const p = providers.data.value?.data
  if (!p) return null
  const on = [p.google && "Google", p.microsoft && "Microsoft"].filter(Boolean)
  return { on: on.length > 0, text: on.length ? `Đang bật: ${on.join(", ")}` : "Đang tắt" }
})
const signupStatus = computed(() => {
  const d = signup.data.value?.data
  return d ? { on: d.enabled, text: d.enabled ? "Đang mở" : "Đang tắt" } : null
})

const groups = computed<{ title: string; tiles: Tile[] }[]>(() => [
  {
    title: "Thương hiệu",
    tiles: [
      { to: "/setting/brand", icon: Paintbrush, title: "Thương hiệu & logo", text: "Tên, màu nhấn, logo sáng/tối, favicon", tone: "violet" },
      { to: "/setting/appearance", icon: Palette, title: "Giao diện mặc định", text: "Cho người chưa tự chọn giao diện riêng", tone: "pink", show: can("settings.manage") },
      { to: "/setting/menu", icon: LayoutList, title: "Menu bên trái", text: "Nhóm trang, thứ tự, icon", tone: "blue" },
      { to: "/setting/columns", icon: Columns3, title: "Cột hiển thị", text: "Chọn và sắp xếp cột của mọi bảng", tone: "teal", show: can("settings.manage") },
    ],
  },
  {
    title: "Kết nối & dữ liệu",
    tiles: [
      { to: "/setting/ai", icon: Bot, title: "Trợ lý Ember", text: "Kết nối Studio trên VPS, quản lý AI và giọng nói", tone: "violet", show: can("settings.manage") },
      { to: "/setting/domains", icon: Globe, title: "Tên miền", text: "Domain tạo link, domain postback + API, domain endpoint", tone: "blue", show: can("settings.manage") },
      { to: "/setting/order-statuses", icon: ListChecks, title: "Trạng thái đơn", text: "Trạng thái bên mình, gán trạng thái đối tác vào đây", tone: "violet", show: can("settings.manage") },
      { to: "/setting/report-fields", icon: TableProperties, title: "Trường báo cáo đơn", text: "Trường chuẩn để gán macro đối tác, hiện chung trong báo cáo", tone: "teal", show: can("settings.manage") },
    ],
  },
  {
    title: "Tài khoản & đăng nhập",
    tiles: [
      { to: "/setting/sign-up#ekyc", icon: ScanFace, title: "eKYC định danh", text: "Bật / tắt eKYC, địa chỉ trang eKYC", tone: "violet", show: can("settings.manage") },
      { to: "/setting/sign-up", icon: UserPlus, title: "Đăng ký tài khoản", text: "Mở đăng ký, gửi mail xác nhận", tone: "green", status: signupStatus.value },
      { to: "/setting/sign-in", icon: KeyRound, title: "Google, Microsoft", text: "Đăng nhập không cần mật khẩu", tone: "amber", status: signInStatus.value },
    ],
  },
  {
    title: "Thông báo & pháp lý",
    tiles: [
      { to: "/setting/mail", icon: Send, title: "Gửi mail", text: "SMTP, Brevo API, kênh gửi theo từng loại thư", tone: "violet", show: can("settings.manage") },
      { to: "/setting/zalo-bot", icon: Bot, title: "Nội dung thông báo", text: "Tiêu đề, nội dung thông báo app / điện thoại / Zalo; kết nối Zalo bot, Zalo OA", tone: "blue", show: can("settings.manage") },
      { to: "/setting/share-meta", icon: Share2, title: "Chia sẻ link (SEO)", text: "Tiêu đề, mô tả, ảnh khi dán link lên Zalo / Facebook; link chiến dịch", tone: "sky", show: can("settings.manage") },
      { to: "/setting/promo-banners", icon: Megaphone, title: "Banner thông báo", text: "Slider giới thiệu camp hot khi người dùng quay lại sau một thời gian", tone: "pink", show: can("settings.manage") },
      { to: "/setting/payout-gateway", icon: Banknote, title: "Rút tiền tự động", text: "Cổng chi hộ: payOS, MoMo, VNPAY, ZaloPay, ngân hàng", tone: "green", show: can("settings.manage") },
      { to: "/setting/mail-templates", icon: Mail, title: "Email", text: "Nội dung thư, logo, màu, chữ ký", tone: "sky" },
      { to: "/setting/legal", icon: FileText, title: "Chính sách, điều khoản", text: "Trang /privacy và /terms", tone: "slate" },
      { to: "/account", icon: UserRound, title: "Tài khoản của tôi", text: "Hồ sơ, mật khẩu, giới thiệu", tone: "rose" },
    ],
  },
])
</script>
<template>
  <div class="hub">
    <PhoneHead title="Cài đặt" sub="Chọn mục cần chỉnh." fallback="/menu" />
    <header class="hub__head">
      <h1>Cài đặt</h1>
      <p>Chọn mục cần chỉnh.</p>
    </header>
    <section v-for="g in groups" :key="g.title" class="hub__group">
      <h2>{{ g.title }}</h2>
      <div class="hub__grid">
        <NuxtLink v-for="t in g.tiles.filter((x) => x.show !== false)" :key="t.to" :to="t.to" class="tile" :class="`tile--${t.tone}`">
          <span class="tile__icon"><component :is="t.icon" :size="26" /></span>
          <span class="tile__title">{{ t.title }}</span>
          <span class="tile__text">{{ t.text }}</span>
          <span v-if="t.status" class="tile__status" :class="{ 'tile__status--on': t.status.on }">{{ t.status.text }}</span>
        </NuxtLink>
      </div>
    </section>
  </div>
</template>
<style scoped>
.hub { display: grid; gap: 22px; }
.hub__head h1 { margin: 0; font-size: 1.6rem; font-weight: 600; }
.hub__head p { margin: 4px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.hub__group { display: grid; gap: 10px; }
.hub__group h2 { margin: 0; font-size: .78rem; font-weight: 700; letter-spacing: .08em; text-transform: uppercase; color: var(--hub-muted, var(--color-body-subtle)); }
.hub__grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 14px; }
.tile {
  --tone: #6d4aff;
  position: relative; display: flex; flex-direction: column; align-items: flex-start; gap: 6px; aspect-ratio: 1 / 1; padding: 20px;
  border-radius: 20px; border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-card, var(--color-neutral-primary, #fff));
  color: inherit; text-decoration: none; overflow: hidden;
  transition: transform .18s ease, box-shadow .18s ease, border-color .18s ease;
}
.tile::after {
  content: ""; position: absolute; right: -40px; bottom: -40px; width: 140px; height: 140px; border-radius: 50%;
  background: radial-gradient(circle, color-mix(in srgb, var(--tone) 16%, transparent), transparent 70%); pointer-events: none;
}
.tile:hover { transform: translateY(-3px); border-color: color-mix(in srgb, var(--tone) 55%, transparent); box-shadow: 0 14px 30px -18px color-mix(in srgb, var(--tone) 70%, transparent); }
.tile:focus-visible { outline: 2px solid var(--tone); outline-offset: 2px; }
.tile__icon {
  display: grid; place-items: center; width: 54px; height: 54px; margin-bottom: auto; border-radius: 16px;
  color: var(--tone); background: color-mix(in srgb, var(--tone) 12%, transparent);
}
.tile__title { font-size: 1rem; font-weight: 650; line-height: 1.3; }
.tile__text { font-size: .8rem; line-height: 1.45; color: var(--hub-muted, var(--color-body-subtle)); }
.tile__status {
  margin-top: 4px; padding: 3px 9px; border-radius: 999px; font-size: .72rem; font-weight: 600;
  background: color-mix(in srgb, currentColor 8%, transparent); color: var(--hub-muted, var(--color-body-subtle));
}
.tile__status--on { background: rgba(22, 163, 74, .12); color: #16a34a; }
.tile--violet { --tone: #6d4aff; }
.tile--pink { --tone: #db2777; }
.tile--blue { --tone: #2563eb; }
.tile--green { --tone: #16a34a; }
.tile--amber { --tone: #d97706; }
.tile--teal { --tone: #0d9488; }
.tile--sky { --tone: #0284c7; }
.tile--slate { --tone: #475569; }
.tile--rose { --tone: #e11d48; }
/* Phone: each group a card of rows (icon, name, one line), like the app's menu. */
@media (max-width: 767px) {
  .hub { gap: 16px; }
  .hub__head { display: none; }
  .hub__group h2 { padding: 0 4px; }
  .hub__grid { display: flex; flex-direction: column; gap: 0; padding: 4px 16px; border-radius: 24px; background: var(--mx-card); box-shadow: var(--mx-shadow); }
  .tile { flex-direction: row; align-items: center; gap: 12px; aspect-ratio: auto; padding: 12px 0; border: 0; border-top: 1px solid var(--mx-line); border-radius: 0; background: transparent; display: grid; grid-template-columns: 44px minmax(0, 1fr) auto; grid-template-areas: "icon title status" "icon text text"; row-gap: 2px; }
  .tile:first-child { border-top: 0; }
  .tile::after { display: none; }
  .tile:hover { transform: none; box-shadow: none; }
  .tile__icon { grid-area: icon; width: 44px; height: 44px; margin: 0; border-radius: 14px; }
  .tile__icon :deep(svg) { width: 22px; height: 22px; }
  .tile__title { grid-area: title; font-size: 14.5px; font-weight: 700; }
  .tile__text { grid-area: text; font-size: 12px; display: -webkit-box; -webkit-line-clamp: 1; -webkit-box-orient: vertical; overflow: hidden; }
  .tile__status { grid-area: status; margin: 0; }
}
@media (prefers-reduced-motion: reduce) { .tile { transition: none; } .tile:hover { transform: none; } }
</style>
