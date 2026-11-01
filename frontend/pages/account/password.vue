<script setup lang="ts">
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Eye, EyeOff } from "lucide-vue-next"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const current = ref("")
const next = ref("")
const again = ref("")
const busy = ref(false)
// Phone (concept M4, 2026-10-11): show / hide, strength, "khớp".
const phone = usePhone()
const reveal = reactive({ current: false, next: false, again: false })
const strength = computed(() => {
  const v = next.value
  if (!v) return 0
  let n = v.length >= 8 ? 1 : 0
  if (v.length >= 12) n++
  if (/[A-Z]/.test(v) && /[a-z]/.test(v)) n++
  if (/\d/.test(v) && /[^A-Za-z0-9]/.test(v)) n++
  return n
})
const strengthText = computed(() => ["Quá ngắn", "Yếu", "Khá", "Mạnh", "Rất mạnh"][strength.value])
const queryClient = useQueryClient()
// Accounts made with Google / Microsoft / Zalo have no password anyone knows: they set one, no current password.
const account = useQuery({ queryKey: ["/api/v1/tenant/account"], queryFn: () => api<{ data: { has_password?: boolean } }>("/api/v1/tenant/account") })
const hasPassword = computed(() => account.data.value?.data.has_password !== false)
async function submit() {
  if (next.value !== again.value) {
    toast({ tone: "error", title: "Mật khẩu nhập lại không khớp" })
    return
  }
  busy.value = true
  try {
    await api("/api/v1/tenant/account/password", { method: "POST", body: { current_password: current.value, new_password: next.value } })
    const was = hasPassword.value
    current.value = ""
    next.value = ""
    again.value = ""
    await queryClient.invalidateQueries({ queryKey: ["/api/v1/tenant/account"] })
    toast({ tone: "success", title: was ? "Đã đổi mật khẩu" : "Đã đặt mật khẩu" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đổi được mật khẩu") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div v-if="phone" class="mx-page mx-page--bar">
    <MxHero :title="hasPassword ? 'Đổi mật khẩu' : 'Đặt mật khẩu'" :sub="hasPassword ? 'Tối thiểu 8 ký tự' : 'Tài khoản tạo bằng Google / Microsoft nên chưa có mật khẩu'" fallback="/account" />
    <form class="mx-body" @submit.prevent="submit">
      <section class="mx-card mx-form">
        <label v-if="hasPassword" class="mx-field"><span>Mật khẩu hiện tại</span><span class="mx-field__in"><input v-model="current" :type="reveal.current ? 'text' : 'password'" autocomplete="current-password" /><button type="button" :aria-label="reveal.current ? 'Ẩn' : 'Hiện'" @click="reveal.current = !reveal.current"><EyeOff v-if="reveal.current" :size="18" /><Eye v-else :size="18" /></button></span></label>
        <label class="mx-field"><span>Mật khẩu mới</span><span class="mx-field__in"><input v-model="next" :type="reveal.next ? 'text' : 'password'" autocomplete="new-password" /><button type="button" :aria-label="reveal.next ? 'Ẩn' : 'Hiện'" @click="reveal.next = !reveal.next"><EyeOff v-if="reveal.next" :size="18" /><Eye v-else :size="18" /></button></span>
          <span v-if="next" class="pw-meter"><i v-for="n in 4" :key="n" :class="{ on: n <= strength }" :data-level="strength" /></span>
          <small v-if="next" :class="strength >= 3 ? 'pw-ok' : strength === 0 ? 'pw-bad' : ''">{{ strengthText }}</small>
        </label>
        <label class="mx-field"><span>Nhập lại mật khẩu mới</span><span class="mx-field__in"><input v-model="again" :type="reveal.again ? 'text' : 'password'" autocomplete="new-password" /><button type="button" :aria-label="reveal.again ? 'Ẩn' : 'Hiện'" @click="reveal.again = !reveal.again"><EyeOff v-if="reveal.again" :size="18" /><Eye v-else :size="18" /></button></span>
          <small v-if="again" :class="again === next ? 'pw-ok' : 'pw-bad'">{{ again === next ? "✓ Khớp" : "Chưa khớp" }}</small>
        </label>
      </section>
      <p class="mx-note">Đổi xong, các máy khác đang đăng nhập tài khoản này sẽ bị đăng xuất.</p>
      <div class="mx-actionbar"><button class="mx-btn" type="submit" :disabled="busy || account.isPending.value">{{ hasPassword ? "Đổi mật khẩu" : "Đặt mật khẩu" }}</button></div>
    </form>
  </div>
  <div v-else class="grid gap-4">
    <PageHeader
      eyebrow="Tài khoản"
      :title="hasPassword ? 'Đổi mật khẩu' : 'Đặt mật khẩu'"
      :description="hasPassword ? 'Mật khẩu mới tối thiểu 8 ký tự.' : 'Tài khoản này tạo bằng Google / Microsoft nên chưa có mật khẩu. Đặt mật khẩu (tối thiểu 8 ký tự) để đăng nhập bằng email khi cần.'"
    />
    <AccountNav />
    <form class="nova-card nova-form" @submit.prevent="submit">
      <Field v-if="hasPassword" label="Mật khẩu hiện tại"><Input v-model="current" type="password" /></Field>
      <Field label="Mật khẩu mới"><Input v-model="next" type="password" /></Field>
      <Field label="Nhập lại"><Input v-model="again" type="password" /></Field>
      <button class="btn btn--primary settings-save" type="submit" :disabled="busy || account.isPending.value">{{ hasPassword ? "Đổi mật khẩu" : "Đặt mật khẩu" }}</button>
    </form>
  </div>
</template>
<style scoped>
.pw-meter { display: grid; grid-template-columns: repeat(4, 1fr); gap: 4px; margin-top: 2px; }
.pw-meter i { height: 5px; border-radius: 3px; background: var(--mx-line); }
.pw-meter i.on { background: #f59e0b; }
.pw-meter i.on[data-level="3"], .pw-meter i.on[data-level="4"] { background: #16a34a; }
.pw-meter i.on[data-level="1"] { background: #dc2626; }
.pw-ok { color: #16a34a !important; font-weight: 700; }
.pw-bad { color: #dc2626 !important; font-weight: 700; }
.settings-save { align-self: flex-start; width: auto; }
</style>
