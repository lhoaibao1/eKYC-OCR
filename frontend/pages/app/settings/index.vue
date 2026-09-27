<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Brand = { brand_name: string; logo_url: string; favicon_url: string; primary_color: string; secondary_color: string; email_from: string }
const client = useQueryClient()
const { can, moduleEnabled } = useAccess()
const brand = useQuery({
  queryKey: ["/api/v1/tenant/branding"],
  queryFn: () => api<{ data: Brand }>("/api/v1/tenant/branding"),
})
const form = reactive<Brand>({ brand_name: "", logo_url: "", favicon_url: "", primary_color: "", secondary_color: "", email_from: "" })
watch(brand.data, (value) => {
  if (!value?.data) return
  Object.assign(form, value.data)
})
const busy = ref(false)
const locked = computed(() => !moduleEnabled("white_label"))
async function save() {
  busy.value = true
  try {
    await api("/api/v1/tenant/branding", { method: "PUT", body: form })
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/context"] })
    toast({ tone: "success", title: "Đã lưu thương hiệu" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được thương hiệu") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Cài đặt" title="Thương hiệu" description="Màu chỉ nhận mã hex. Email gửi đi được lưu nhưng chưa được gửi." />
    <Alert v-if="locked" tone="warning" title="Thương hiệu đang khóa">Giấy phép chưa cho đổi thương hiệu. API vẫn là nơi quyết định.</Alert>
    <LoadingState v-else-if="brand.isPending.value" />
    <form v-else class="grid max-w-xl gap-3" @submit.prevent="save">
      <Field label="Tên thương hiệu"><Input v-model="form.brand_name" /></Field>
      <Field label="URL logo"><Input v-model="form.logo_url" /></Field>
      <Field label="URL favicon"><Input v-model="form.favicon_url" /></Field>
      <Field label="Màu chính"><Input v-model="form.primary_color" placeholder="#0f6e56" /></Field>
      <Field label="Màu phụ"><Input v-model="form.secondary_color" placeholder="#e7f5f0" /></Field>
      <Field label="Email gửi đi"><Input v-model="form.email_from" /></Field>
      <Button type="submit" :disabled="busy || !can('settings.manage')">Lưu</Button>
    </form>
  </div>
</template>
