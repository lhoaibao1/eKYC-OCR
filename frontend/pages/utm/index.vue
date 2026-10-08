<script setup lang="ts">
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const base = ref("")
const source = ref("")
const medium = ref("")
const campaign = ref("")
const content = ref("")
const term = ref("")
const built = computed(() => {
  if (!base.value) return ""
  try {
    const url = new URL(base.value)
    if (source.value) url.searchParams.set("utm_source", source.value)
    if (medium.value) url.searchParams.set("utm_medium", medium.value)
    if (campaign.value) url.searchParams.set("utm_campaign", campaign.value)
    if (content.value) url.searchParams.set("utm_content", content.value)
    if (term.value) url.searchParams.set("utm_term", term.value)
    return url.toString()
  } catch {
    return ""
  }
})
</script>
<template>
  <div class="grid max-w-xl gap-4">
    <PageHeader eyebrow="Công cụ" title="Tạo UTM" description="Gắn tham số UTM vào URL đích. Lưu chúng lên link theo dõi vẫn làm ở mục Tạo link. Công cụ này không tự tạo link." />
    <Card class="grid gap-3 p-4">
      <Field label="URL đích"><Input v-model="base" placeholder="https://advertiser.example/offer" /></Field>
      <Field label="utm_source"><Input v-model="source" /></Field>
      <Field label="utm_medium"><Input v-model="medium" /></Field>
      <Field label="utm_campaign"><Input v-model="campaign" /></Field>
      <Field label="utm_content"><Input v-model="content" /></Field>
      <Field label="utm_term"><Input v-model="term" /></Field>
      <Alert v-if="base && !built" tone="warning" title="URL không hợp lệ" />
      <Alert v-else-if="built" tone="info" title="Đích">{{ built }}</Alert>
    </Card>
  </div>
</template>
