<script setup lang="ts">
import { format } from "date-fns"
const props = defineProps<{ title: string; module: string }>()
const route = useRoute()
const tenant = useTenantStore()
const locked = computed(() => route.query.locked === props.module || tenant.modules[props.module] !== true)
const expiry = computed(() => {
  const raw = tenant.context?.license?.expires_at
  if (!raw) return ""
  return format(new Date(raw), "dd MMM yyyy")
})
</script>
<template>
  <div class="grid gap-4">
    <header>
      <p class="text-xs uppercase tracking-wide text-ink/60">{{ module }}</p>
      <h1 class="text-2xl font-semibold">{{ title }}</h1>
    </header>
    <p v-if="tenant.context?.license" class="text-sm text-ink/70">
      License {{ tenant.context.license.effective_status }}
      <span v-if="expiry"> · expires {{ expiry }}</span>
    </p>
    <EmptyState
      v-if="locked && module !== 'dashboard'"
      title="Module locked"
      body="The server license does not enable this module. Hiding it in the menu is not the security boundary."
    />
    <EmptyState
      v-else
      title="Not built in this phase"
      body="This screen is a licensed place in the product. It does not show invented orders, clicks, or money."
    />
  </div>
</template>
