<script setup lang="ts">
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { loginSchema } from "~/schemas/auth"
import { ApiError } from "~/lib/api/client"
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
    formError.value = err instanceof ApiError ? err.message : "Sign in failed"
  }
})
</script>
<template>
  <main class="mx-auto grid min-h-screen max-w-md place-items-center px-4">
    <form class="grid w-full gap-4 rounded-lg border border-line bg-panel p-6" @submit="submit">
      <div>
        <p class="text-xs uppercase tracking-[0.16em] text-ink/50">Control and tenant access</p>
        <h1 class="mt-1 text-2xl font-semibold">Sign in</h1>
      </div>
      <Field label="Email" :error="errors.email">
        <input v-model="email" v-bind="emailAttrs" class="rounded border border-line px-3 py-2" type="email" autocomplete="username" />
      </Field>
      <Field label="Password" :error="errors.password">
        <input v-model="password" v-bind="passwordAttrs" class="rounded border border-line px-3 py-2" type="password" autocomplete="current-password" />
      </Field>
      <p v-if="formError" class="text-sm text-warn">{{ formError }}</p>
      <Button type="submit" :disabled="isSubmitting">Continue</Button>
    </form>
  </main>
</template>
