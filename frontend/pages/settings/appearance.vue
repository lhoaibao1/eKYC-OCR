<script setup lang="ts">
import { saveAppearance, useAppearance } from "~/composables/useAppearance"
import { errorMessage } from "~/lib/feedback"

// The unit's default look: what people see until they pick their own (Tài khoản → Giao diện).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { can } = useAccess()
const look = useAppearance()
const busy = ref(false)
const message = ref("")
const row = computed(() => look.data.value?.data)

async function choose(patch: { ui_system?: string; color_mode?: string }) {
  if (!can("settings.manage") || !row.value) return
  busy.value = true
  message.value = ""
  try {
    await saveAppearance({ ui_system: (patch.ui_system || row.value.ui_system) as never, color_mode: (patch.color_mode || row.value.color_mode) as never })
    message.value = "Đã lưu giao diện mặc định."
  } catch (err) {
    message.value = errorMessage(err, "Không lưu được giao diện")
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <div class="nova-pagehead">
      <PageHeader eyebrow="Cài đặt" title="Giao diện mặc định" description="Giao diện và chế độ sáng/tối cho người chưa tự chọn. Mỗi người vẫn tự đổi giao diện của riêng mình ở Tài khoản → Giao diện; thiết lập ở đây không ghi đè lựa chọn đó." />
    </div>
    <ThemePicker :ui="row?.ui_system || 'astra'" :mode="row?.color_mode || 'dark'" :busy="busy" :disabled="!can('settings.manage')" @choose="choose" />
    <p v-if="message" class="nova-pagehead__desc">{{ message }}</p>
  </div>
</template>
