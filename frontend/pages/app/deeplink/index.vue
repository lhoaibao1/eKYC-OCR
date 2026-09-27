<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const route = useRoute()
const links = useQuery({
  queryKey: ["/api/v1/tracking-links"],
  queryFn: () => api<{ data: { code: string; status: string }[] }>("/api/v1/tracking-links"),
})
const code = ref(typeof route.query.code === "string" ? route.query.code : "")
const destination = ref("")
const built = computed(() => {
  if (!code.value) return ""
  const params = new URLSearchParams()
  if (destination.value) params.set("url", destination.value)
  const query = params.toString()
  return `/api/v1/track/${code.value}${query ? `?${query}` : ""}`
})
</script>
<template>
  <div class="grid max-w-xl gap-4">
    <PageHeader eyebrow="Công cụ" title="Deeplink" description="Ghép đường theo dõi công khai cho một mã ngắn đã có. Đích chuyển hướng là đích đang lưu trên link. Tham số url gắn cho lớp bọc của Publisher. Trình theo dõi không ghi đè URL đích của chiến dịch." />
    <Card class="grid gap-3 p-4">
      <Field label="Mã theo dõi">
        <Select v-model="code" :options="(links.data.value?.data ?? []).filter((row) => row.status === 'active').map((row) => ({ label: row.code, value: row.code }))" placeholder="Mã đang hoạt động" />
      </Field>
      <Field label="Ghi chú đích của Publisher"><Input v-model="destination" placeholder="https://publisher.example/landing" /></Field>
      <Alert v-if="built" tone="info" title="Đường dẫn">{{ built }}</Alert>
    </Card>
  </div>
</template>
