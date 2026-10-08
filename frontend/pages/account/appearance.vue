<script setup lang="ts">
import { saveUIPref, useAppearance } from "~/composables/useAppearance"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// A person's own look: interface style and light/dark, for them only. No permission needed.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const session = useSessionStore()
const look = useAppearance()
const busy = ref(false)
const defaults = computed(() => ({ ui: look.data.value?.data.ui_system || "astra", mode: look.data.value?.data.color_mode || "dark" }))
async function choose(patch: { ui_system?: string; color_mode?: string }) {
  busy.value = true
  try {
    await saveUIPref(patch)
    toast({ tone: "success", title: patch.ui_system === "" ? "Đã dùng lại giao diện mặc định" : "Đã đổi giao diện của bạn" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Tài khoản" title="Giao diện của tôi" description="Chọn kiểu giao diện và sáng/tối cho riêng bạn. Người khác không bị ảnh hưởng." />
    <AccountNav />
    <ThemePicker :ui="session.uiPref.ui_system" :mode="session.uiPref.color_mode" :defaults="defaults" :busy="busy" @choose="choose" />
  </div>
</template>
