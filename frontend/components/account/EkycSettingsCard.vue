<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Save, ScanFace } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Where the eKYC site lives. Empty: the app's own /ekyc. Once ekyc.<domain> points at this server, put it here.
const client = useQueryClient()
const { can } = useAccess()
const key = ["/api/v1/tenant/ekyc-settings"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: { url: string; effective: string; enabled: boolean } }>("/api/v1/tenant/ekyc-settings") })
const url = ref("")
const enabled = ref(true)
watch(() => query.data.value?.data, (v) => {
  url.value = v?.url ?? ""
  enabled.value = v?.enabled ?? true
}, { immediate: true })
const saving = ref(false)
async function save() {
  saving.value = true
  try {
    client.setQueryData(key, await api("/api/v1/tenant/ekyc-settings", { method: "PUT", body: { url: url.value, enabled: enabled.value } }))
    await useTenantStore().load(true)
    toast({ tone: "success", title: enabled.value ? "Đã bật eKYC" : "Đã tắt eKYC", description: enabled.value ? undefined : "Thành viên tự nhập thông tin định danh trong Tài khoản." })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <section id="ekyc" class="nova-card ekc">
    <h2><ScanFace :size="18" /> Trang eKYC</h2>
    <label class="ekc-switch">
      <input v-model="enabled" type="checkbox" :disabled="!can('settings.manage')" />
      <span><b>Bật eKYC</b> — thành viên mới phải chụp CCCD và xác thực khuôn mặt trên trang eKYC trước khi dùng hệ thống.</span>
    </label>
    <p v-if="!enabled" class="ekc-off">Đang tắt: không cần eKYC. Thành viên tự nhập CCCD, ngày sinh, ngày cấp, nơi cấp, địa chỉ ở Tài khoản → Định danh (bắt buộc trước khi dùng), rồi bổ sung ngân hàng và mã số thuế.</p>
    <p>Người dùng định danh trên trang riêng này. Để trống thì dùng <code>{{ query.data.value?.data.effective }}</code>.</p>
    <Field label="Địa chỉ trang eKYC"><Input v-model="url" placeholder="https://ekyc.3rdvn.io.vn" :disabled="!can('settings.manage')" /></Field>
    <div><Button v-if="can('settings.manage')" type="button" :disabled="saving" @click="save"><Save :size="15" /> Lưu</Button></div>
  </section>
</template>
<style scoped>
.ekc { display: grid; gap: 10px; }
.ekc h2 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 1rem; font-weight: 600; }
.ekc p { margin: 0; font-size: .88rem; color: var(--hub-muted, var(--color-body-subtle)); }
.ekc-switch { display: flex; align-items: flex-start; gap: 10px; font-size: .92rem; cursor: pointer; }
.ekc-switch input { width: 18px; height: 18px; margin-top: 2px; accent-color: var(--hub-accent, #6d4aff); }
.ekc .ekc-off { padding: 10px 12px; border-radius: 10px; background: rgba(217, 119, 6, .08); color: #b45309; }
</style>
