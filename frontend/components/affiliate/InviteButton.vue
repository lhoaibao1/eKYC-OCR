<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Check, Copy, Share2, UserPlus, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { toast } from "~/stores/toast"

// Link mời CTV in the top bar (owner, 2026-10-28: the big card on Trang chủ / Thành viên was ugly — "đưa nó lên
// trên"): a TeamLead / AM gets a small "Mời CTV" button on every page; it opens their invite link with copy and
// share. Whoever signs up through it lands in their line (backend/server/member_invite.go). /account/referral keeps
// the full page (new link, who joined). `round` is the phone's icon button.
const props = defineProps<{ round?: boolean }>()
const tenant = useTenantStore()
const on = computed(() => Boolean(tenant.context?.can_refer))
const query = useQuery({
  queryKey: ["/api/v1/tenant/account/referral"],
  enabled: on,
  queryFn: () => api<{ data: { invite: string; link: string } }>("/api/v1/tenant/account/referral"),
})
const link = computed(() => query.data.value?.data.link || "")
const open = ref(false)
const box = ref<HTMLElement | null>(null)
const pop = ref<HTMLElement | null>(null)
function outside(e: PointerEvent) {
  const t = e.target as Node
  if (open.value && !box.value?.contains(t) && !pop.value?.contains(t)) open.value = false
}
onMounted(() => document.addEventListener("pointerdown", outside))
onBeforeUnmount(() => document.removeEventListener("pointerdown", outside))
const route = useRoute()
watch(() => route.fullPath, () => (open.value = false))

const copied = ref(false)
async function copy() {
  try {
    await navigator.clipboard.writeText(link.value)
    copied.value = true
    setTimeout(() => (copied.value = false), 1600)
  } catch {
    toast({ tone: "error", title: "Không chép được, hãy bôi đen và chép tay" })
  }
}
const canShare = typeof navigator !== "undefined" && "share" in navigator
function share() {
  navigator.share({ title: "Mời bạn làm CTV 3RDHub", text: "Đăng ký làm cộng tác viên qua link này:", url: link.value }).catch(() => {})
}
</script>

<template>
  <div v-if="on && link" ref="box" class="ivb" :class="{ 'ivb--round': props.round }">
    <button v-if="props.round" type="button" class="au-round" aria-label="Mời CTV" :aria-expanded="open" @click="open = !open"><UserPlus :size="20" /></button>
    <button v-else type="button" class="ivb__pill" :aria-expanded="open" @click="open = !open"><UserPlus :size="15" /> Mời CTV</button>
    <!-- On the phone the panel goes to <body>, above the cards of the home screen. -->
    <Teleport to="body" :disabled="!props.round">
    <div v-if="open" ref="pop" class="ivb__pop" :class="{ 'ivb__pop--phone': props.round }" role="dialog" aria-label="Link mời CTV">
      <header><b>Link mời CTV</b><button type="button" class="ivb__x" aria-label="Đóng" @click="open = false"><X :size="15" /></button></header>
      <p>Người đăng ký qua link này vào thẳng nhánh của bạn.</p>
      <code>{{ link }}</code>
      <div class="ivb__acts">
        <button type="button" class="ivb__btn ivb__btn--main" @click="copy"><component :is="copied ? Check : Copy" :size="15" /> {{ copied ? "Đã chép" : "Chép link" }}</button>
        <button v-if="canShare" type="button" class="ivb__btn" @click="share"><Share2 :size="15" /> Chia sẻ</button>
      </div>
      <NuxtLink to="/account/referral" class="ivb__more">Người đã mời · tạo link mới</NuxtLink>
    </div>
    </Teleport>
  </div>
</template>

<style scoped>
.ivb { position: relative; display: inline-flex; }
.ivb__pill { display: inline-flex; align-items: center; gap: 6px; height: 34px; padding: 0 14px; border: 0; border-radius: 999px; background: linear-gradient(120deg, #6a4bff, #a855f7); color: #fff; font: inherit; font-size: .84rem; font-weight: 700; cursor: pointer; white-space: nowrap; }
.ivb__pill:hover { filter: brightness(1.06); }
.ivb__pop { position: absolute; top: calc(100% + 8px); right: 0; z-index: 900; width: 340px; display: grid; gap: 10px; padding: 14px; border-radius: 16px; border: 1px solid var(--hub-line, #e5e7eb); background: var(--hub-card, #fff); color: var(--hub-text, #111); box-shadow: 0 18px 44px rgba(15, 10, 40, .18); }
.ivb__pop header { display: flex; align-items: center; justify-content: space-between; }
.ivb__pop header b { font-size: .95rem; }
.ivb__x { display: grid; place-items: center; width: 26px; height: 26px; border: 0; border-radius: 8px; background: transparent; color: var(--hub-muted, #6b7280); cursor: pointer; }
.ivb__pop p { margin: 0; font-size: .8rem; color: var(--hub-muted, #6b7280); }
.ivb__pop code { padding: 8px 10px; border-radius: 10px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 8%, transparent); font-size: .78rem; overflow-wrap: anywhere; }
.ivb__acts { display: flex; gap: 8px; }
.ivb__btn { flex: 1; display: inline-flex; align-items: center; justify-content: center; gap: 6px; height: 36px; border: 1px solid var(--hub-line, #e5e7eb); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .84rem; font-weight: 600; cursor: pointer; }
.ivb__btn--main { border-color: transparent; background: var(--hub-accent, #6d4aff); color: #fff; }
.ivb__more { justify-self: center; font-size: .78rem; color: var(--hub-accent, #6d4aff); text-decoration: none; }
.ivb__pop--phone { position: fixed; z-index: 1000; top: calc(70px + env(safe-area-inset-top, 0px)); left: 16px; right: 16px; width: auto; background: #17142b; border-color: rgba(255, 255, 255, .1); color: #f4f3fa; }
.ivb__pop--phone code { background: rgba(255, 255, 255, .08); }
.ivb__pop--phone .ivb__btn { border-color: rgba(255, 255, 255, .2); }
.ivb__pop--phone .ivb__btn--main { background: #fff; color: #5b3df0; }
.ivb__pop--phone .ivb__more { color: #c4b5fd; }
</style>
