<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Name = "google" | "microsoft" | "zalo"
type Identities = { identities: { provider: Name; email: string; linked_at: string }[]; providers: Record<Name, boolean> }

const route = useRoute()
const client = useQueryClient()
const key = ["/api/v1/auth/identities"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Identities }>("/api/v1/auth/identities") })
const rows = computed(() => {
  const data = query.data.value?.data
  return (["google", "microsoft", "zalo"] as const).map((name) => ({
    name,
    label: { google: "Google", microsoft: "Microsoft", zalo: "Zalo" }[name],
    enabled: Boolean(data?.providers[name]),
    link: data?.identities.find((i) => i.provider === name),
  }))
})

// The provider sends the browser back here with ?oauth=… after a link attempt.
const results: Record<string, { tone: "success" | "error"; title: string }> = {
  linked: { tone: "success", title: "Đã liên kết. Lần sau bạn đăng nhập bằng nút này được." },
  taken: { tone: "error", title: "Tài khoản này đã liên kết với một người dùng khác." },
  cancelled: { tone: "error", title: "Bạn đã hủy liên kết." },
  domain: { tone: "error", title: "Tài khoản này không thuộc tên miền được phép." },
}
onMounted(() => {
  const r = results[String(route.query.oauth || "")]
  if (r) {
    toast(r)
    navigateTo({ query: {} }, { replace: true })
  }
})

function link(name: Name) {
  window.location.href = `/api/v1/auth/oauth/${name}/start?link=1`
}
const busy = ref("")
async function unlink(name: Name) {
  busy.value = name
  try {
    const res = await api<{ data: Identities }>(`/api/v1/auth/identities/${name}`, { method: "DELETE" })
    client.setQueryData(key, res)
    toast({ tone: "success", title: "Đã gỡ liên kết" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gỡ được") })
  } finally {
    busy.value = ""
  }
}
const when = (iso: string) => new Date(iso).toLocaleDateString("vi-VN")
const phone = usePhone() // concept M7 (2026-10-11)
</script>
<template>
  <div :class="phone ? 'mx-page' : 'grid gap-4'">
    <MxHero v-if="phone" title="Đăng nhập liên kết" sub="Đăng nhập không cần mật khẩu" fallback="/account" />
    <template v-else>
      <PageHeader eyebrow="Tài khoản" title="Đăng nhập liên kết" description="Nối tài khoản Google, Microsoft hoặc Zalo để đăng nhập không cần mật khẩu. Zalo phải liên kết ở đây trước rồi mới đăng nhập bằng Zalo được." />
      <AccountNav />
    </template>
    <div :class="phone ? 'mx-body' : 'contents'">
    <LoadingState v-if="query.isPending.value && !phone" />
    <section v-else-if="!query.isPending.value" :class="phone ? 'mx-card link-list' : 'nova-card link-list'">
      <div v-for="row in rows" :key="row.name" class="link-row">
        <span class="link-logo">
          <svg v-if="row.name === 'google'" viewBox="0 0 48 48" width="20" height="20" aria-hidden="true">
            <path fill="#FFC107" d="M43.6 20.5H42V20H24v8h11.3C33.7 32.7 29.2 36 24 36c-6.6 0-12-5.4-12-12s5.4-12 12-12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 12.9 4 4 12.9 4 24s8.9 20 20 20 20-8.9 20-20c0-1.3-.1-2.4-.4-3.5z" />
            <path fill="#FF3D00" d="m6.3 14.7 6.6 4.8C14.7 15.1 19 12 24 12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 16.3 4 9.7 8.3 6.3 14.7z" />
            <path fill="#4CAF50" d="M24 44c5.2 0 9.9-2 13.4-5.2l-6.2-5.2C29.2 35.1 26.7 36 24 36c-5.2 0-9.6-3.3-11.3-8l-6.5 5C9.5 39.6 16.2 44 24 44z" />
            <path fill="#1976D2" d="M43.6 20.5H42V20H24v8h11.3c-.8 2.2-2.2 4.2-4.1 5.6l6.2 5.2C37 39.2 44 34 44 24c0-1.3-.1-2.4-.4-3.5z" />
          </svg>
          <svg v-else-if="row.name === 'zalo'" viewBox="0 0 48 48" width="22" height="22" aria-hidden="true">
            <rect width="48" height="48" rx="12" fill="#0068FF" />
            <text x="24" y="29.5" text-anchor="middle" font-family="Arial, Helvetica, sans-serif" font-weight="700" font-size="14" fill="#fff">Zalo</text>
          </svg>
          <svg v-else viewBox="0 0 21 21" width="18" height="18" aria-hidden="true">
            <rect x="1" y="1" width="9" height="9" fill="#F25022" /><rect x="11" y="1" width="9" height="9" fill="#7FBA00" />
            <rect x="1" y="11" width="9" height="9" fill="#00A4EF" /><rect x="11" y="11" width="9" height="9" fill="#FFB900" />
          </svg>
        </span>
        <div class="link-text">
          <strong>{{ row.label }}</strong>
          <small v-if="row.link">{{ row.link.email || "Đã liên kết" }} · từ {{ when(row.link.linked_at) }}</small>
          <small v-else-if="row.enabled">Chưa liên kết</small>
          <small v-else>Quản trị viên chưa bật cách đăng nhập này</small>
        </div>
        <button v-if="row.link" type="button" class="link-btn" :disabled="busy === row.name" @click="unlink(row.name)">Gỡ liên kết</button>
        <button v-else type="button" class="link-btn link-btn--primary" :disabled="!row.enabled" @click="link(row.name)">Liên kết</button>
      </div>
    </section>
    <p v-if="phone" class="mx-note">Zalo phải liên kết ở đây trước rồi mới đăng nhập bằng Zalo được. Giữ ít nhất một cách đăng nhập (mật khẩu hoặc tài khoản liên kết).</p>
    </div>
  </div>
</template>
<style scoped>
.link-list { display: grid; gap: 4px; }
.link-row { display: flex; align-items: center; gap: 14px; padding: 12px 6px; }
.link-row + .link-row { border-top: 1px solid var(--hub-line, var(--color-border-default)); }
.link-logo { display: grid; place-items: center; width: 40px; height: 40px; border-radius: 11px; background: #fff; border: 1px solid var(--hub-line, var(--color-border-default)); }
.link-text { display: grid; gap: 2px; min-width: 0; flex: 1; }
.link-text small { overflow-wrap: anywhere; }
.contents { display: contents; }
.link-text small { color: var(--hub-muted, var(--color-body-subtle)); }
.link-btn { margin-left: auto; padding: 8px 14px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; cursor: pointer; font-size: .86rem; }
.link-btn--primary { border-color: transparent; background: var(--hub-accent, var(--color-brand)); color: #fff; }
.link-btn:disabled { opacity: .5; cursor: not-allowed; }
</style>
