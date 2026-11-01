<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Check, Copy, RefreshCw, Share2, UserRound, Users } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const tenant = useTenantStore()
if (tenant.loaded && !tenant.context?.can_refer) await navigateTo("/menu", { replace: true })
type Person = { name: string; email: string }
type Referral = { code: string; invite: string; link: string; manager: Person | null; referred: Person[]; signup_open: boolean; can_refer: boolean }
const query = useQuery({ queryKey: ["/api/v1/tenant/account/referral"], enabled: () => Boolean(tenant.context?.can_refer), queryFn: () => api<{ data: Referral }>("/api/v1/tenant/account/referral") })
const data = computed(() => query.data.value?.data)
const client = useQueryClient()
// Link mời CTV (owner, 2026-10-28): the link carries a random invite code of this TeamLead / AM, so whoever signs up
// through it lands in their line. A new link retires the old one (backend/server/member_invite.go).
const rotating = ref(false)
async function newLink() {
  if (!(await askConfirm({ kind: "warning", title: "Tạo link mời mới? Link cũ sẽ không dùng được nữa; người đã đăng ký qua link cũ vẫn thuộc nhánh của bạn.", ok: "Tạo link mới" }))) return
  rotating.value = true
  try {
    const res = await api<{ data: Referral }>("/api/v1/tenant/account/referral/invite", { method: "POST", body: {} })
    client.setQueryData(["/api/v1/tenant/account/referral"], res)
    toast({ tone: "success", title: "Đã tạo link mời mới" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tạo được link mới") })
  } finally {
    rotating.value = false
  }
}

const copied = ref("")
// Phone (concept M6, 2026-10-11).
const phone = usePhone()
const canShare = typeof navigator !== "undefined" && "share" in navigator
function shareLink() {
  if (data.value?.link) navigator.share({ title: "Mời bạn làm CTV 3RDHub", text: "Đăng ký làm cộng tác viên qua link này:", url: data.value.link }).catch(() => {})
}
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
  <div v-if="phone" class="mx-page">
    <MxHero title="Mời CTV" sub="Người đăng ký qua link của bạn vào thẳng nhánh của bạn" fallback="/account" />
    <div class="mx-body">
      <template v-if="data">
        <p v-if="!data.can_refer" class="mx-alert">Mã của bạn chỉ dùng để giới thiệu khi bạn là TeamLead hoặc AM.</p>
        <section class="rf-card">
          <small>Link mời CTV — người đăng ký qua link vào thẳng nhánh của bạn</small>
          <strong>{{ data.invite }}</strong>
          <div class="rf-acts">
            <button type="button" @click="copy(data.link || data.invite)"><component :is="copied ? Check : Copy" :size="16" /> {{ copied ? "Đã chép" : data.link ? "Chép link" : "Chép mã" }}</button>
            <button v-if="canShare && data.link" type="button" class="rf-share" @click="shareLink"><Share2 :size="16" /> Chia sẻ</button>
          </div>
          <small v-if="data.link" class="rf-url">{{ data.link }}</small>
          <small v-else>Chưa mở đăng ký tài khoản nên chưa có link; người mới vẫn nhập được mã khi đăng ký sau này.</small>
          <button type="button" class="rf-new" :disabled="rotating" @click="newLink"><RefreshCw :size="14" /> Tạo link mới (bỏ link cũ)</button>
          <small>Mã nhân viên của bạn: {{ data.code }} (người mới vẫn có thể tự nhập)</small>
          <small v-if="data.link && !data.signup_open">Đăng ký đang tắt, link chỉ dùng được khi quản trị viên mở lại.</small>
        </section>
        <section class="mx-card">
          <small class="rf-label">Người quản lý bạn</small>
          <div v-if="data.manager" class="mx-row rf-first"><span class="mx-row__icon rf-av">{{ data.manager.name.slice(0, 2).toUpperCase() }}</span><span class="mx-row__main"><b>{{ data.manager.name }}</b><small>{{ data.manager.email }}</small></span></div>
          <p v-else class="mx-note">Chưa có.</p>
        </section>
        <section class="mx-card">
          <div class="mx-sect"><h2>Bạn đã giới thiệu</h2><b class="rf-count">{{ data.referred.length }} người</b></div>
          <div v-for="(p, i) in data.referred" :key="p.email" class="mx-row" :class="{ 'rf-first': i === 0 }"><span class="mx-row__icon rf-av">{{ p.name.slice(0, 2).toUpperCase() }}</span><span class="mx-row__main"><b>{{ p.name }}</b><small>{{ p.email }}</small></span></div>
          <p v-if="!data.referred.length" class="mx-note">Chưa có ai.</p>
        </section>
      </template>
    </div>
  </div>
  <div v-else class="grid gap-4">
    <PageHeader eyebrow="Tài khoản" title="Mời CTV" description="Link mời CTV của bạn. Người đăng ký qua link hoặc nhập mã sẽ do bạn quản lý." />
    <AccountNav />
    <LoadingState v-if="query.isPending.value" />
    <template v-else-if="data">
      <p v-if="!data.can_refer" class="nova-card ref-warn">Mã của bạn chỉ dùng để giới thiệu khi bạn là <b>TeamLead</b> hoặc <b>AM</b>. Người đăng ký nhập mã của vai trò khác sẽ bị báo mã không đúng.</p>
      <section class="nova-card ref-hero">
        <div class="ref-code">
          <small>Mã mời CTV</small>
          <strong>{{ data.invite }}</strong>
          <button type="button" class="ref-btn" @click="copy(data.invite)">
            <component :is="copied === data.invite ? Check : Copy" :size="15" /> {{ copied === data.invite ? "Đã chép" : "Chép mã" }}
          </button>
          <small>Mã nhân viên: <b>{{ data.code }}</b> — người mới vẫn có thể tự nhập.</small>
        </div>
        <div class="ref-link">
          <small>Link mời CTV — ai đăng ký qua link này (email, Google hay Microsoft) đều vào thẳng nhánh của bạn</small>
          <template v-if="data.link">
            <code>{{ data.link }}</code>
            <button type="button" class="ref-btn ref-btn--primary" @click="copy(data.link)">
              <component :is="copied === data.link ? Check : Copy" :size="15" /> {{ copied === data.link ? "Đã chép" : "Chép link" }}
            </button>
          </template>
          <p v-else class="ref-muted">Chưa mở đăng ký tài khoản, nên chưa có link. Người mới vẫn nhập được mã khi đăng ký sau này.</p>
          <p v-if="data.link && !data.signup_open" class="ref-muted">Đăng ký đang tắt, link chỉ dùng được khi quản trị viên mở lại.</p>
          <button type="button" class="ref-btn" :disabled="rotating" @click="newLink"><RefreshCw :size="15" /> Tạo link mới (bỏ link cũ)</button>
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
.rf-card { display: flex; flex-direction: column; gap: 10px; padding: 18px; border-radius: 24px; background: linear-gradient(135deg, #1e1452, #6a4bff); color: #fff; }
.rf-card small { font-size: 12px; opacity: .8; }
.rf-card strong { font-size: 30px; letter-spacing: .08em; font-weight: 900; }
.rf-url { overflow-wrap: anywhere; }
.rf-new { align-self: flex-start; display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border: 1px solid rgba(255, 255, 255, .35); border-radius: 999px; background: transparent; color: #fff; font: inherit; font-size: 12.5px; font-weight: 700; cursor: pointer; }
.rf-acts { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); gap: 8px; }
.rf-acts button { display: inline-flex; align-items: center; justify-content: center; gap: 6px; height: 44px; border: 0; border-radius: 13px; background: rgba(255, 255, 255, .18); color: #fff; font: inherit; font-size: 13.5px; font-weight: 800; cursor: pointer; }
.rf-acts .rf-share { background: #fff; color: #6a4bff; }
.rf-label { font-size: 12px; color: var(--mx-muted); }
.rf-first { border-top: 0; }
.rf-av { background: var(--mx-violet-t); color: var(--mx-violet); font-size: 12px; font-weight: 800; }
.rf-count { font-size: 13px; color: var(--mx-violet); }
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
