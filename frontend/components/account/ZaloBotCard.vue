<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Bot, CheckCircle2, CircleAlert } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Settings → Zalo Bot: the bot connection. The token is write-only.
type View = { has_token: boolean; name: string; account: string; bot_link: string; hooked: boolean; linked_members: number }
const client = useQueryClient()
const key = ["/api/v1/tenant/zalo-bot"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: View }>("/api/v1/tenant/zalo-bot") })
const v = computed(() => query.data.value?.data)
const token = ref("")
const link = ref("")
watch(() => v.value?.bot_link, (l) => { link.value = l ?? "" }, { immediate: true })
const busy = ref(false)
async function save() {
  busy.value = true
  try {
    client.setQueryData(key, await api<{ data: View }>("/api/v1/tenant/zalo-bot", { method: "PUT", body: { ...(token.value ? { token: token.value } : {}), bot_link: link.value } }))
    token.value = ""
    toast({ tone: "success", title: v.value?.hooked ? "Zalo Bot đã kết nối" : "Đã lưu, nhưng chưa kết nối được bot" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <section class="nova-card zb">
    <header class="zb__head">
      <span class="zb__icon"><Bot :size="20" /></span>
      <div>
        <h2>Zalo Bot (thông báo)</h2>
        <p>Kênh gửi thông báo qua Zalo. Mỗi thành viên tự liên kết Zalo của mình ở Tài khoản → Thông báo Zalo rồi sẽ nhận tin từ bot.</p>
      </div>
    </header>
    <p v-if="v?.has_token" class="zb__status" :class="{ 'zb__status--ok': v.hooked }">
      <CheckCircle2 v-if="v.hooked" :size="15" /><CircleAlert v-else :size="15" />
      <span><b>{{ v.name || "Bot" }}</b> <template v-if="v.account">({{ v.account }})</template> · {{ v.hooked ? "đang nhận tin nhắn" : "chưa kết nối — bấm Lưu & kết nối" }} · {{ v.linked_members }} thành viên đã liên kết</span>
    </p>
    <div class="zb__grid">
      <Field label="Token HTTP API"><Input v-model="token" type="password" autocomplete="new-password" :placeholder="v?.has_token ? 'Đã lưu. Để trống nếu giữ nguyên' : 'Dán token từ Zalo Bot Creator'" /></Field>
      <Field label="Link mở bot"><Input v-model="link" placeholder="Dán link chia sẻ từ Zalo Bot Creator" spellcheck="false" /></Field>
    </div>
    <p v-if="v?.has_token && !v.bot_link" class="zb__warn">Chưa có link mở bot: thành viên không có nút “Mở bot” và mã QR, phải tự tìm tên bot trên Zalo. Dán link theo hướng dẫn dưới.</p>
    <details class="zb__how" :open="v?.has_token && !v.bot_link">
      <summary>Lấy link mở bot ở đâu?</summary>
      <ol>
        <li>Trên điện thoại, mở Zalo và vào mini app <b>Zalo Bot Creator</b> (tìm “Zalo Bot Manager” rồi chọn Tạo bot / Quản lý bot).</li>
        <li>Chọn bot <b>{{ v?.name || "của hệ thống" }}</b>, bấm nút <b>Chia sẻ</b> rồi <b>Sao chép link</b>.</li>
        <li>Dán link vào ô “Link mở bot” ở trên rồi bấm Lưu &amp; kết nối. Thành viên sẽ thấy nút “Mở bot trên Zalo” và mã QR ở Tài khoản → Thông báo Zalo.</li>
      </ol>
    </details>
    <p class="zb__note">Token cũng lấy trong Zalo Bot Creator.</p>
    <div><Button type="button" :disabled="busy" @click="save">{{ busy ? "Đang kiểm tra…" : "Lưu & kết nối" }}</Button></div>
  </section>
</template>
<style scoped>
.zb { display: grid; gap: 12px; }
.zb__head { display: flex; gap: 14px; align-items: flex-start; }
.zb__head h2 { margin: 0; font-size: 1.1rem; font-weight: 600; color: inherit; }
.zb__head p { margin: 4px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .86rem; line-height: 1.5; }
.zb__icon { display: grid; place-items: center; flex: none; width: 44px; height: 44px; border-radius: 12px; color: #0068ff; background: rgba(0, 104, 255, .1); }
.zb__status { display: flex; gap: 8px; align-items: center; margin: 0; padding: 8px 12px; border-radius: 10px; font-size: .86rem; background: rgba(217, 119, 6, .08); color: #b45309; }
.zb__status--ok { background: rgba(22, 163, 74, .1); color: #15803d; }
.zb__status :deep(svg) { display: inline-block !important; flex: none; }
.zb__grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 12px; }
.zb__note { margin: 0; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.zb__warn { margin: 0; padding: 8px 12px; border-radius: 10px; background: rgba(217, 119, 6, .08); color: #b45309; font-size: .86rem; }
.zb__how { padding: 10px 14px; border: 1px dashed var(--color-border-default); border-radius: 12px; font-size: .88rem; }
.zb__how summary { cursor: pointer; font-weight: 600; }
.zb__how ol { margin: 8px 0 0; padding-left: 20px; display: grid; gap: 6px; line-height: 1.5; }
@media (max-width: 640px) { .zb__grid { grid-template-columns: minmax(0, 1fr); } }
</style>
