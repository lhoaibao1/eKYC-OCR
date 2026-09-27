<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { statusLabel, statusTone } from "~/lib/affiliate/present"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const code = ref("")
const links = useQuery({
  queryKey: ["/api/v1/tracking-links"],
  queryFn: () => api<{ data: { code: string; status: string; campaign_id: string; publisher_id: string }[] }>("/api/v1/tracking-links"),
})
const match = computed(() => links.data.value?.data.find((row) => row.code === code.value.trim()))
</script>
<template>
  <div class="grid max-w-xl gap-4">
    <PageHeader eyebrow="Công cụ" title="Kiểm tra link" description="Tra mã ngắn trong link theo dõi của doanh nghiệp này. Không phát sinh lượt click." />
    <Card class="grid gap-3 p-4">
      <Field label="Mã ngắn"><Input v-model="code" placeholder="Dán mã vào đây" /></Field>
      <LoadingState v-if="links.isPending.value" />
      <ErrorState v-else-if="links.isError.value" title="Không tải được link theo dõi." body="Yêu cầu danh sách thất bại." />
      <Alert v-else-if="code && !match" tone="warning" title="Không thuộc doanh nghiệp này">Không có link theo dõi dùng mã đó.</Alert>
      <Card v-else-if="match" class="grid gap-1 p-3 text-sm">
        <p>Trạng thái <Badge :tone="statusTone(match.status)">{{ statusLabel(match.status) }}</Badge></p>
        <p>Chiến dịch {{ match.campaign_id }}</p>
        <p>Publisher {{ match.publisher_id }}</p>
        <p class="text-muted">Đường công khai /api/v1/track/{{ match.code }}</p>
      </Card>
    </Card>
  </div>
</template>
