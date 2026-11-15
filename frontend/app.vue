<script setup lang="ts">
import EmberDock from "~/components/ember/EmberDock.vue"
import StatusStrip from "~/components/layout/StatusStrip.vue"
import UatBadge from "~/components/layout/UatBadge.vue"
import UpdateGate from "~/components/layout/UpdateGate.vue"
import "~/assets/pbi-feedback.css"
useAppearanceApply()
// No "install the app" gate on phones any more (owner, 2026-11-04: "bỏ tính năng bắt cài app pwa đi, nó phiền quá");
// installing stays possible from the app settings (components/layout/AppPwaSettings.vue).
// doisoat.3rdvn.io.vn shows only the report: no Ember, no mascot.
const route=useRoute()
const reportHost = computed(()=>route.path==='/bi'||route.path==='/auth/reconcile'||import.meta.client&&window.location.hostname.startsWith("doisoat."))
// …and its messages and confirm dialogs look like Power BI's (assets/pbi-feedback.css; owner, 2026-10-31).
watchEffect(()=>{if(import.meta.client)document.documentElement.classList.toggle('pbi',reportHost.value)})
</script>
<template>
  <TooltipProvider :delay-duration="200">
    <NuxtLayout>
      <NuxtPage />
    </NuxtLayout>
    <EmberDock v-if="!reportHost && route.path !== '/account/consent'" />
    <Toaster />
    <ConfirmHost />
    <MascotStage v-if="!reportHost" />
    <StatusStrip />
    <UatBadge />
    <UpdateGate />
    <!-- No loading effect at all (owner, 2026-10-03 / 2026-10-07): no robot, no top bar, no spinners. -->
  </TooltipProvider>
</template>
