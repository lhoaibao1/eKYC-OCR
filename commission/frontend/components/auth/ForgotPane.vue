<script setup lang="ts">
import { ArrowRight, LoaderCircle, Mail } from "lucide-vue-next"
import { errorMessage } from "~/lib/feedback"
import { api } from "~/lib/api/client"

const props = defineProps<{ email?: string; enabled: boolean; plain?: boolean }>()
const emit = defineEmits<{ back: [] }>()
const email = ref(props.email || "")
watch(() => props.email, (v) => {
  if (v && !email.value) email.value = v
})
const busy = ref(false)
const error = ref("")
const sentTo = ref("")
async function submit() {
  const value = email.value.trim().toLowerCase()
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value)) {
    error.value = "Email không hợp lệ."
    return
  }
  busy.value = true
  error.value = ""
  try {
    await api("/api/v1/auth/password/forgot", { method: "POST", body: { email: value } })
    sentTo.value = value
  } catch (err) {
    error.value = errorMessage(err, "Không gửi được")
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div v-if="!enabled" class="login__pane">
    <div class="login__done">
      <p>Chưa bật đặt lại mật khẩu qua email. Hãy liên hệ quản trị viên để được cấp lại mật khẩu.</p>
    </div>
  </div>
  <div v-else-if="sentTo" class="login__pane">
    <div class="login__done">
      <Mascot v-if="!plain" mood="success" :size="112" />
      <h1>Kiểm tra hộp thư</h1>
      <p>Nếu <strong>{{ sentTo }}</strong> có tài khoản, chúng tôi đã gửi đường dẫn đặt lại mật khẩu. Đường dẫn có hiệu lực 1 giờ và chỉ dùng được một lần.</p>
      <p class="login__switch"><button type="button" class="login__linkbtn" @click="sentTo = ''">Gửi lại</button> · <button type="button" class="login__linkbtn" @click="emit('back')">Về đăng nhập</button></p>
    </div>
  </div>
  <form v-else class="login__pane" novalidate @submit.prevent="submit">
    <label class="login__field" :class="{ 'is-error': error }">
      <span class="login__label">Email</span>
      <span class="login__control">
        <Mail :size="18" class="login__icon" />
        <input v-model="email" type="text" inputmode="email" autocomplete="email" spellcheck="false" placeholder="ban@congty.vn" />
      </span>
    </label>
    <Transition name="login-alert">
      <div v-if="error" class="login__alert" role="alert">{{ error }}</div>
    </Transition>
    <button type="submit" class="login__submit" :disabled="busy">
      <span class="login__submit-shine" aria-hidden="true" />
      <LoaderCircle v-if="busy" :size="18" class="login__spin" />
      <span>{{ "Gửi đường dẫn đặt lại" }}</span>
      <ArrowRight v-if="!busy" :size="18" class="login__arrow" />
    </button>
  </form>
</template>
