<script setup lang="ts">
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { loginSchema } from "~/schemas/auth"
import { errorMessage } from "~/lib/feedback"
import { api } from "~/lib/api/client"

definePageMeta({ middleware: ["guest"], layout: "default" })
const session = useSessionStore()
const formError = ref("")
const { handleSubmit, errors, defineField, isSubmitting } = useForm({ validationSchema: toTypedSchema(loginSchema) })
const [email, emailAttrs] = defineField("email")
const [password, passwordAttrs] = defineField("password")
const submit = handleSubmit(async (values) => {
  formError.value = ""
  try {
    await api("/api/v1/auth/login", { method: "POST", body: values })
    session.loaded = false
    await session.load(true)
    await navigateTo(session.platformRole ? "/control/dashboard" : "/app/dashboard")
  } catch (err) {
    formError.value = errorMessage(err, "Không đăng nhập được")
  }
})
</script>
<template>
  <main class="grid min-h-dvh lg:grid-cols-[minmax(0,1.1fr)_minmax(22rem,0.9fr)]">
    <section class="hidden flex-col justify-between bg-[#10221e] px-10 py-12 text-[#e6f3ef] lg:flex">
      <div>
        <p class="text-[11px] font-semibold tracking-wide text-[#8fd0c0]">Mạng affiliate</p>
        <h1 class="mt-3 max-w-md text-3xl font-semibold tracking-tight text-white">Nhà quảng cáo, Publisher và thanh toán trên một bàn làm việc.</h1>
        <ol class="mt-8 grid max-w-md gap-2 text-sm text-white/75">
          <li>1. Nhà quảng cáo</li>
          <li>2. Dự án</li>
          <li>3. Chiến dịch</li>
          <li>4. Publisher</li>
          <li>5. Link theo dõi</li>
          <li>6. Lượt click → chuyển đổi → Postback</li>
          <li>7. Hoa hồng → sổ → thanh toán</li>
        </ol>
      </div>
      <p class="max-w-sm text-xs text-white/50">Điều hành là bàn riêng của chủ hệ thống: doanh nghiệp, giấy phép và mức dùng. Không phải màn hình mạng affiliate.</p>
    </section>
    <section class="grid place-items-center bg-background px-4 py-10">
      <form class="grid w-full max-w-sm gap-4 rounded-lg border border-border bg-surface p-6 shadow-xs" @submit="submit">
        <div>
          <p class="text-[11px] font-semibold text-accent lg:hidden">Mạng affiliate</p>
          <h2 class="mt-1 text-xl font-semibold tracking-tight">Đăng nhập</h2>
          <p class="mt-1 text-sm text-muted">Cùng một tài khoản. Chủ hệ thống vào bàn điều hành. Người của doanh nghiệp vào màn hình hiệu quả.</p>
        </div>
        <Field label="Email" :error="errors.email">
          <Input v-model="email" v-bind="emailAttrs" type="text" inputmode="email" autocomplete="username" spellcheck="false" aria-label="Email" />
        </Field>
        <Field label="Mật khẩu" :error="errors.password">
          <Input v-model="password" v-bind="passwordAttrs" type="password" autocomplete="current-password" aria-label="Mật khẩu" />
        </Field>
        <Alert v-if="formError" tone="danger" :title="formError" />
        <Button type="submit" :disabled="isSubmitting">Đăng nhập</Button>
      </form>
    </section>
  </main>
</template>
