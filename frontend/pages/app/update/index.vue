<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { statusLabel } from "~/lib/copy"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type UpdateView = {
  state: string
  current_version: string
  channel: string
  license_status: string
  update_available: boolean
  latest_allowed_version?: string
  release_notes?: string
  denied?: string
}
type UpdateRun = {
  state: string
  previous_version?: string
  target_version?: string
  current_version?: string
  failure_reason?: string
  rollback_result?: string
}

const phaseText: Record<string, string> = {
  checking: "Đang kiểm tra",
  updating: "Đang cập nhật",
  available: "Đã có bản mới",
  up_to_date: "Đã là phiên bản mới nhất",
  license_blocked: "Giấy phép không cho phép cập nhật",
  denied: "Giấy phép không cho phép cập nhật",
  succeeded: "Cập nhật thành công",
  failed: "Cập nhật thất bại",
  rolled_back: "Đã khôi phục phiên bản trước",
  rollback_failed: "Cập nhật thất bại",
  error: "Không thể kiểm tra",
}

const client = useQueryClient()
const phase = ref<"idle" | "checking" | "updating">("idle")
const run = ref<UpdateRun | null>(null)
const query = useQuery({
  queryKey: ["/api/v1/tenant/update"],
  queryFn: () => api<{ data: UpdateView }>("/api/v1/tenant/update"),
})
const view = computed(() => query.data.value?.data)
const headline = computed(() => {
  if (phase.value === "checking") return phaseText.checking
  if (phase.value === "updating") return phaseText.updating
  if (run.value?.state && phaseText[run.value.state]) return phaseText[run.value.state]
  if (query.isError.value) return phaseText.error
  if (!view.value) return phaseText.checking
  return phaseText[view.value.state] ?? phaseText.error
})

async function check() {
  phase.value = "checking"
  run.value = null
  try {
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/update"] })
    await query.refetch()
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thể kiểm tra") })
  } finally {
    phase.value = "idle"
  }
}

async function apply() {
  phase.value = "updating"
  try {
    const res = await api<{ data: UpdateRun }>("/api/v1/tenant/update", { method: "POST" })
    run.value = res.data
    await query.refetch()
    if (res.data.state === "succeeded") toast({ tone: "success", title: "Cập nhật thành công" })
    else if (res.data.state === "rolled_back") toast({ tone: "error", title: "Đã khôi phục phiên bản trước" })
    else toast({ tone: "error", title: "Cập nhật thất bại" })
  } catch (err) {
    run.value = { state: "failed" }
    toast({ tone: "error", title: errorMessage(err, "Cập nhật thất bại") })
  } finally {
    phase.value = "idle"
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Hệ thống" title="Cập nhật" description="3RDVN HUB chỉ hiện bản mà giấy phép của máy này được phép nhận." />
    <section class="grid gap-3 rounded-[16px] border border-[#e6ebf1] bg-white p-4 sm:grid-cols-2">
      <p class="sm:col-span-2"><span class="text-[#64748b]">Trạng thái</span><br />{{ headline }}</p>
      <p><span class="text-[#64748b]">Phiên bản hiện tại</span><br />{{ view?.current_version || "—" }}</p>
      <p><span class="text-[#64748b]">Bản mới được phép</span><br />{{ view?.latest_allowed_version || "—" }}</p>
      <p><span class="text-[#64748b]">Kênh</span><br />{{ view?.channel || "—" }}</p>
      <p><span class="text-[#64748b]">Trạng thái giấy phép</span><br />{{ statusLabel(view?.license_status) }}</p>
      <p v-if="view?.release_notes" class="sm:col-span-2 whitespace-pre-wrap"><span class="text-[#64748b]">Ghi chú phát hành</span><br />{{ view.release_notes }}</p>
    </section>
    <div class="flex flex-wrap gap-2">
      <Button type="button" variant="outline" :disabled="phase !== 'idle'" @click="check">Kiểm tra cập nhật</Button>
      <Button v-if="view?.update_available" type="button" :disabled="phase !== 'idle'" @click="apply">Cập nhật</Button>
    </div>
  </div>
</template>
