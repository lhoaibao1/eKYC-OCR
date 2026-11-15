<script setup lang="ts">
import { trimLogo } from "~/lib/trimLogo"
import { ShieldCheck } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useSignOut } from "~/composables/useSignOut"

// Đồng ý Điều khoản và xử lý dữ liệu cá nhân (owner, 2026-11-15; Nghị định 356/2025/NĐ-CP Điều 6): asked before
// anything else in the app (middleware/tenant.ts, tenant context consent_required), again when the texts get a new
// version. Two unticked boxes — the terms, and the processing of personal data for the purposes in the policy — and
// the server records who, when, which version, IP and browser (backend/server/consent.go). Saying no signs out.
definePageMeta({ layout: "default", middleware: ["tenant"] })
const tenant = useTenantStore()
const look = useAppearance()
const brand = computed(() => look.data.value?.data.product_name || "3RDHub Vietnam")
const logo = computed(() => trimLogo(look.data.value?.data.sidebar_logo_url || look.data.value?.data.logo_url))
const terms = ref(false)
const data = ref(false)
const busy = ref(false)
const { signOut, busy: leaving } = useSignOut()
useHead({ title: "Đồng ý điều khoản" })

async function agree() {
  if (!terms.value || !data.value || busy.value) return
  busy.value = true
  try {
    await api("/api/v1/tenant/account/consents", { method: "POST", body: { purpose: "dieu_khoan" } })
    await tenant.load(true)
    await navigateTo("/dashboard", { replace: true })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Chưa lưu được, thử lại") })
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <main class="cs">
    <section class="cs__card">
      <header class="cs__head">
        <img v-if="logo" :src="logo" :alt="brand" class="cs__logo" />
        <span class="cs__icon"><ShieldCheck :size="22" /></span>
      </header>
      <h1>Điều khoản và dữ liệu cá nhân</h1>
      <p class="cs__lead">Trước khi dùng {{ brand }}, vui lòng đọc và cho biết bạn có đồng ý hay không. Chúng tôi lưu lại lựa chọn của bạn kèm thời điểm.</p>

      <ul class="cs__facts">
        <li>Dữ liệu dùng để quản lý tài khoản, ghi nhận và chi trả hoa hồng, thực hiện nghĩa vụ thuế, chống gian lận và gửi thông báo cho bạn.</li>
        <li>Ảnh định danh, khuôn mặt và tài khoản ngân hàng là dữ liệu nhạy cảm; chúng tôi sẽ hỏi riêng khi bạn cung cấp.</li>
        <li>Chúng tôi không bán dữ liệu cá nhân. Bạn có quyền xem, sửa, yêu cầu xóa và rút lại sự đồng ý.</li>
      </ul>

      <label class="cs__box">
        <input v-model="terms" type="checkbox" />
        <span>Tôi đã đọc và đồng ý <NuxtLink to="/terms" target="_blank">Điều khoản sử dụng</NuxtLink>.</span>
      </label>
      <label class="cs__box">
        <input v-model="data" type="checkbox" />
        <span>Tôi đồng ý để {{ brand }} xử lý dữ liệu cá nhân của tôi cho các mục đích nêu tại mục 3 của <NuxtLink to="/privacy" target="_blank">Chính sách bảo vệ dữ liệu cá nhân</NuxtLink>.</span>
      </label>

      <button type="button" class="cs__btn" :disabled="!terms || !data || busy" @click="agree">Đồng ý và tiếp tục</button>
      <button type="button" class="cs__no" :disabled="leaving" @click="signOut">Không đồng ý và đăng xuất</button>
    </section>
  </main>
</template>

<style scoped>
.cs { min-height: 100dvh; display: grid; place-items: center; padding: 24px 16px; background: #f5f6fb; color: #1f2540; }
.cs__card { width: 100%; max-width: 560px; padding: clamp(22px, 4vw, 36px); background: #fff; border: 1px solid #e3e6ef; border-radius: 20px; box-shadow: 0 12px 40px rgba(13, 42, 102, .08); }
.cs__head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 18px; }
.cs__logo { height: 40px; }
.cs__icon { display: grid; place-items: center; width: 42px; height: 42px; border-radius: 12px; background: #e8eefc; color: #0d2a66; }
.cs h1 { margin: 0 0 8px; font-size: 1.45rem; font-weight: 750; color: #0f1733; }
.cs__lead { margin: 0 0 14px; color: #4a5272; line-height: 1.6; }
.cs__facts { margin: 0 0 18px; padding-left: 20px; list-style: disc; color: #2c3454; font-size: .92rem; line-height: 1.6; }
.cs__facts li { display: list-item; list-style: disc; margin: 4px 0; }
.cs__box { display: flex; gap: 10px; align-items: flex-start; margin-bottom: 10px; padding: 12px 14px; border: 1px solid #dfe3ee; border-radius: 12px; line-height: 1.55; cursor: pointer; }
.cs__box:has(input:checked) { border-color: #0d2a66; background: #f3f6fe; }
.cs__box input { flex: none; width: 18px; height: 18px; margin-top: 3px; accent-color: #0d2a66; }
.cs__box a { color: #0d2a66; font-weight: 600; text-decoration: underline; }
.cs__btn { width: 100%; margin-top: 8px; padding: 12px; border: 0; border-radius: 12px; background: #0d2a66; color: #fff; font-weight: 700; font-size: 1rem; cursor: pointer; }
.cs__btn:disabled { opacity: .45; cursor: not-allowed; }
.cs__no { width: 100%; margin-top: 8px; padding: 10px; border: 0; background: none; color: #6b7393; font-size: .9rem; cursor: pointer; text-decoration: underline; }
</style>
