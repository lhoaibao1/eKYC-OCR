<script setup lang="ts">
import { saveAppearance, useAppearance } from "~/composables/useAppearance"
import { normalizeImage } from "~/lib/image/normalize"
import { errorMessage } from "~/lib/feedback"
import { useQueryClient } from "@tanstack/vue-query"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { can } = useAccess()
const look = useAppearance()
const client = useQueryClient()
const busy = ref(false)
const message = ref("")
const form = reactive({ product_name: "", browser_title: "", tagline: "", sidebar_title: "", accent: "" })
watch(() => look.data.value?.data, (row) => {
  if (!row) return
  form.product_name = row.product_name
  form.browser_title = row.browser_title
  form.tagline = row.tagline
  form.sidebar_title = row.sidebar_title
  form.accent = row.accent
}, { immediate: true })

async function save() {
  busy.value = true
  message.value = ""
  try {
    await saveAppearance({ ...form })
    message.value = "Đã lưu thương hiệu."
  } catch (err) {
    message.value = errorMessage(err, "Không lưu được thương hiệu")
  } finally {
    busy.value = false
  }
}

async function upload(kind: string, event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  busy.value = true
  message.value = ""
  try {
    const body = new FormData()
    body.set("kind", kind)
    body.set("file", await normalizeImage(file))
    const res = await fetch("/api/v1/tenant/appearance/asset", { method: "POST", credentials: "include", body })
    const payload = await res.json()
    if (!res.ok) throw new Error(payload?.error?.message || "Không tải được ảnh")
    client.setQueryData(["appearance"], payload)
    message.value = "Đã cập nhật ảnh."
  } catch (err) {
    message.value = errorMessage(err, "Không tải được ảnh")
  } finally {
    busy.value = false
    input.value = ""
  }
}
</script>
<template>
  <div class="grid gap-4">
    <div class="nova-pagehead">
      <PageHeader eyebrow="Hệ thống" title="Thương hiệu" description="Tên, tiêu đề trình duyệt, logo và màu nhấn của cài đặt này. Không sửa mã nguồn." />
    </div>
    <form class="nova-card nova-form" @submit.prevent="save">
      <Field label="Tên sản phẩm"><Input v-model="form.product_name" :disabled="!can('settings.manage')" /></Field>
      <Field label="Tiêu đề trình duyệt"><Input v-model="form.browser_title" :disabled="!can('settings.manage')" /></Field>
      <Field label="Tiêu đề sidebar"><Input v-model="form.sidebar_title" :disabled="!can('settings.manage')" /></Field>
      <Field label="Tagline"><Input v-model="form.tagline" :disabled="!can('settings.manage')" /></Field>
      <Field label="Màu thương hiệu"><Input v-model="form.accent" placeholder="#6d4aff" :disabled="!can('settings.manage')" /></Field>
      <button class="btn btn--primary" type="submit" :disabled="busy || !can('settings.manage')">Lưu</button>
      <p class="nova-pagehead__desc">{{ message }}</p>
    </form>
    <section class="nova-card grid gap-3">
      <h2 class="nova-wh__title">Ảnh</h2>
      <p class="nova-pagehead__desc">PNG, JPEG, GIF hoặc ICO. Tối đa 5 MB, ảnh lớn được tự thu nhỏ. Không nhận file thực thi.</p>
      <Field label="Favicon"><input type="file" accept="image/png,image/jpeg,image/gif,image/x-icon" :disabled="!can('settings.manage')" @change="upload('favicon', $event)" /></Field>
      <Field label="Logo"><input type="file" accept="image/*,.heic,.heif" :disabled="!can('settings.manage')" @change="upload('logo', $event)" /></Field>
      <Field label="Logo topbar"><input type="file" accept="image/*,.heic,.heif" :disabled="!can('settings.manage')" @change="upload('topbar', $event)" /></Field>
      <Field label="Logo sidebar"><input type="file" accept="image/*,.heic,.heif" :disabled="!can('settings.manage')" @change="upload('sidebar', $event)" /></Field>
      <img v-if="look.data.value?.data.logo_url" :src="look.data.value.data.logo_url" alt="Logo hiện tại" style="max-height: 48px" />
    </section>
  </div>
</template>
