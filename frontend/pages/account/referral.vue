<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Check, Copy, UserRound, Users } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const tenant = useTenantStore()
if (tenant.loaded && !tenant.context?.can_refer) await navigateTo("/account", { replace: true })
type Person = { name: string; email: string }
type Referral = { code: string; link: string; manager: Person | null; referred: Person[]; signup_open: boolean; can_refer: boolean }
const query = useQuery({ queryKey: ["/api/v1/tenant/account/referral"], enabled: () => Boolean(tenant.context?.can_refer), queryFn: () => api<{ data: Referral }>("/api/v1/tenant/account/referral") })
const data = computed(() => query.data.value?.data)

const copied = ref("")
async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = text
    setTimeout(() => (copied.value = copied.value === text ? "" : copied.value), 1600)
  } catch {
    toast({ tone: "error", title: "Không chép được, hãy bôi đen và chép tay" })
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Tài khoản" title="Giới thiệu" description="Mã nhân viên của bạn. Người đăng ký nhập mã này sẽ do bạn quản lý." />
    <AccountNav />
    <LoadingState v-if="query.isPending.value" />
    <template v-else-if="data">
      <p v-if="!data.can_refer" class="nova-card ref-warn">Mã của bạn chỉ dùng để giới thiệu khi bạn là <b>TeamLead</b> hoặc <b>AM</b>. Người đăng ký nhập mã của vai trò khác sẽ bị báo mã không đúng.</p>
      <section class="nova-card ref-hero">
        <div class="ref-code">
          <small>Mã giới thiệu của bạn</small>
          <strong>{{ data.code }}</strong>
          <button type="button" class="ref-btn" @click="copy(data.code)">
            <component :is="copied === data.code ? Check : Copy" :size="15" /> {{ copied === data.code ? "Đã chép" : "Chép mã" }}
          </button>
        </div>
        <div class="ref-link">
          <small>Link đăng ký có sẵn mã</small>
          <template v-if="data.link">
            <code>{{ data.link }}</code>
            <button type="button" class="ref-btn ref-btn--primary" @click="copy(data.link)">
              <component :is="copied === data.link ? Check : Copy" :size="15" /> {{ copied === data.link ? "Đã chép" : "Chép link" }}
            </button>
          </template>
          <p v-else class="ref-muted">Chưa mở đăng ký tài khoản, nên chưa có link. Người mới vẫn nhập được mã khi đăng ký sau này.</p>
          <p v-if="data.link && !data.signup_open" class="ref-muted">Đăng ký đang tắt, link chỉ dùng được khi quản trị viên mở lại.</p>
        </div>
      </section>

      <div class="ref-grid">
        <section class="nova-card">
          <h2 class="ref-title"><UserRound :size="17" /> Người quản lý bạn</h2>
          <p v-if="data.manager" class="ref-person"><b>{{ data.manager.name }}</b><span>{{ data.manager.email }}</span></p>
          <p v-else class="ref-muted">Chưa có.</p>
        </section>
        <section class="nova-card">
          <h2 class="ref-title"><Users :size="17" /> Bạn đã giới thiệu <span class="ref-count">{{ data.referred.length }}</span></h2>
          <ul v-if="data.referred.length" class="ref-list">
            <li v-for="p in data.referred" :key="p.email" class="ref-person"><b>{{ p.name }}</b><span>{{ p.email }}</span></li>
          </ul>
          <p v-else class="ref-muted">Chưa có ai.</p>
        </section>
      </div>
    </template>
  </div>
</template>
<style scoped>
.ref-hero { display: grid; grid-template-columns: minmax(220px, 280px) minmax(0, 1fr); gap: 20px; align-items: stretch; }
.ref-code, .ref-link { display: grid; gap: 8px; align-content: start; }
.ref-code { padding: 16px; border-radius: 14px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 8%, transparent); border: 1px dashed color-mix(in srgb, var(--hub-accent, #6d4aff) 40%, transparent); }
.ref-code small, .ref-link small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .8rem; }
.ref-code strong { font-size: 1.9rem; letter-spacing: .14em; font-family: ui-monospace, monospace; color: var(--hub-accent, var(--color-brand)); }
.ref-link code { padding: 10px 12px; border-radius: 10px; background: color-mix(in srgb, currentColor 5%, transparent); overflow-wrap: anywhere; font-size: .88rem; }
.ref-btn {
  justify-self: start; display: inline-flex; align-items: center; gap: 6px; padding: 7px 14px; border-radius: 999px; cursor: pointer; font-size: .84rem; color: inherit;
  border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-card, var(--color-neutral-primary));
}
.ref-btn--primary { border-color: transparent; background: var(--hub-accent, var(--color-brand)); color: #fff; }
.ref-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; align-items: start; }
.ref-title { display: flex; align-items: center; gap: 8px; margin: 0 0 10px; font-size: 1rem; font-weight: 600; }
.ref-count { padding: 1px 8px; border-radius: 999px; font-size: .78rem; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, var(--color-brand)); }
.ref-list { display: grid; gap: 4px; margin: 0; padding: 0; list-style: none; }
.ref-person { display: grid; gap: 1px; margin: 0; padding: 8px 0; }
.ref-list .ref-person + .ref-person { border-top: 1px solid var(--hub-line, var(--color-border-default)); }
.ref-person span { color: var(--hub-muted, var(--color-body-subtle)); font-size: .84rem; }
.ref-warn { margin: 0; font-size: .9rem; color: #b45309; background: rgba(245, 158, 11, .1); border-color: rgba(245, 158, 11, .35); }
.ref-muted { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; }
@media (max-width: 900px) { .ref-hero, .ref-grid { grid-template-columns: minmax(0, 1fr); } }
</style>
