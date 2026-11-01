<script setup lang="ts">
// For an admin on the Tích hợp API pages: which Partner account the page works on (?partner=). Keys and postbacks
// always belong to a Partner; the admin creates them for it.
const t = usePartnerTarget()
const route = useRoute()
const options = computed(() => (t.partners.data.value?.data ?? []).map((p) => ({ value: p.id, label: `${p.name}${p.code ? ` · ${p.code}` : ""}` })))
// The pick follows the admin through the sidebar's Tích hợp API pages (their links carry no ?partner=).
const memo = "hub.integration.partner"
watch(() => t.partner.value, (v) => { try { if (v) sessionStorage.setItem(memo, v) } catch {} }, { immediate: true })
onMounted(() => {
  if (!t.asAdmin.value || t.partner.value) return
  let saved = ""
  try { saved = sessionStorage.getItem(memo) ?? "" } catch {}
  if (saved) navigateTo({ path: route.path, query: { ...route.query, partner: saved } }, { replace: true })
})
const value = computed({
  get: () => t.partner.value,
  set: (v: string) => navigateTo({ path: route.path, query: v ? { partner: v } : {} }),
})
</script>
<template>
  <section v-if="t.asAdmin.value" class="nova-card itg-card ppk">
    <label>Đối tác (tài khoản Partner)<Combobox v-model="value" :options="options" placeholder="Chọn đối tác" /></label>
    <p v-if="t.current.value" class="itg-muted">{{ t.current.value.email }}{{ t.current.value.code ? ` · Pub ID ${t.current.value.code}` : "" }} · {{ t.current.value.postbacks }} postback</p>
    <p v-else-if="t.partners.data.value && !options.length" class="itg-muted">Chưa có đối tác. Thêm ở trang <NuxtLink to="/integration/partners">Đối tác</NuxtLink>.</p>
    <p v-else class="itg-muted">Quản trị tạo API key và postback hộ đối tác; đối tác đăng nhập cũng tự làm được.</p>
  </section>
</template>
<style scoped>
.ppk { display: grid; gap: 6px; }
.ppk label { display: grid; gap: 5px; max-width: 460px; font-size: .8rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
</style>
