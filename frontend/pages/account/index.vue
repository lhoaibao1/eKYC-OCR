<script setup lang="ts">
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useAccount } from "~/composables/useAccount"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
// Phone: tab "Tôi" (components/account/MobileMe.vue); the profile form opens from it with ?edit=1.
const phone = usePhone()
const route = useRoute()
// The phone account hub is the Tôi tab now (pages/menu.vue, 2026-10-24); /account always opens the form.
const hub = computed(() => false && phone.value && route.query.edit !== "1")
const { form, pending, load, save } = useAccount()
const busy = ref(false)
const emailOpen = ref(false)
onMounted(() => { load().catch((err) => toast({ tone: "error", title: errorMessage(err, "Không tải được") })) })
async function submit() {
  busy.value = true
  try {
    await save()
    toast({ tone: "success", title: "Đã lưu thông tin cá nhân" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <MobileMe v-if="hub" />
  <div v-else class="grid gap-4">
    <PageHeader eyebrow="Tài khoản" title="Thông tin cá nhân" description="Tên và số điện thoại của chính bạn." />
    <AccountNav />
    <AvatarCard />
    <LoadingState v-if="pending" />
    <form v-else class="nova-card nova-form" @submit.prevent="submit">
      <Field label="Email đăng nhập">
        <div class="acc-email">
          <Input :model-value="form.email" disabled />
          <Button type="button" variant="outline" @click="emailOpen = true">Đổi email</Button>
        </div>
      </Field>
      <Field label="Tên hiển thị"><Input v-model="form.display_name" /></Field>
      <Field label="Số điện thoại"><Input v-model="form.phone" /></Field>
      <button class="btn btn--primary settings-save" type="submit" :disabled="busy">Lưu</button>
    </form>
    <EmailChangeDialog v-model:open="emailOpen" :current="form.email" />
  </div>
</template>
<style scoped>
.acc-email { display: flex; gap: 8px; }
.acc-email > :first-child { flex: 1; min-width: 0; }
.settings-save { align-self: flex-start; width: auto; }
</style>
