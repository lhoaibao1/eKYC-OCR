<script setup lang="ts">
import { Camera, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Your avatar: the mascot until you upload a photo of your own. The chosen photo opens in AvatarCropper (drag / zoom,
// owner 2026-12-12) and goes up as the square the person picked.
const session = useSessionStore()
const busy = ref(false)
const input = ref<HTMLInputElement | null>(null)
const name = computed(() => session.user?.display_name || session.user?.email || "")

const picked = ref<File | null>(null)

function pick(event: Event) {
  const el = event.target as HTMLInputElement
  const file = el.files?.[0]
  el.value = ""
  if (!file) return
  if (file.type && !file.type.startsWith("image/") && !/\.(heic|heif)$/i.test(file.name)) return toast({ tone: "error", title: "Hãy chọn một tệp ảnh" })
  picked.value = file
}
async function upload(blob: Blob) {
  picked.value = null
  busy.value = true
  try {
    const form = new FormData()
    form.append("file", blob, "avatar.jpg")
    const res = await api<{ data: { avatar_url: string } }>("/api/v1/tenant/account/avatar", { method: "POST", body: form })
    if (session.user) session.user.avatar_url = res.data.avatar_url
    toast({ tone: "success", title: "Đã đổi ảnh đại diện" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tải được ảnh") })
  } finally {
    busy.value = false
  }
}
async function remove() {
  busy.value = true
  try {
    await api("/api/v1/tenant/account/avatar", { method: "DELETE" })
    if (session.user) session.user.avatar_url = ""
    toast({ tone: "success", title: "Đã về ảnh mặc định (mascot)" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được ảnh") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <section class="nova-card av">
    <UserAvatar :src="session.user?.avatar_url" :name="name" :size="88" />
    <div class="av-body">
      <h2>Ảnh đại diện</h2>
      <p>{{ session.user?.avatar_url ? "Ảnh của bạn hiện ở thanh trên cùng, danh sách thành viên và hồ sơ." : "Đang dùng mascot 3RDVN mặc định. Tải ảnh của bạn lên để thay." }}</p>
      <div class="av-actions">
        <Button type="button" :disabled="busy" @click="input?.click()"><Camera :size="15" /> {{ session.user?.avatar_url ? "Đổi ảnh" : "Tải ảnh lên" }}</Button>
        <Button v-if="session.user?.avatar_url" type="button" variant="outline" :disabled="busy" @click="remove"><Trash2 :size="15" /> Về mascot</Button>
      </div>
      <input ref="input" type="file" accept="image/*,.heic,.heif" hidden @change="pick" />
    </div>
    <AvatarCropper v-if="picked" :file="picked" @done="upload" @cancel="picked = null" />
  </section>
</template>
<style scoped>
.av { display: flex; align-items: center; gap: 18px; }
.av-body { display: grid; gap: 6px; min-width: 0; }
.av-body h2 { margin: 0; font-size: 1rem; font-weight: 600; }
.av-body p { margin: 0; font-size: .88rem; color: var(--hub-muted, var(--color-body-subtle)); }
.av-actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 4px; }
</style>
