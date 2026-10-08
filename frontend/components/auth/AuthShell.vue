<script setup lang="ts">
import NetworkBackdrop from "~/components/auth/NetworkBackdrop.vue"
import "~/assets/auth.css"

// The animated frame: card on the right, the left side left open (slot "side") for content added later.
</script>
<template>
  <main class="login">
    <NetworkBackdrop />
    <!-- Left side is kept free on purpose: the owner will put content here later. -->
    <section class="login__side"><slot name="side" /></section>
    <section class="login__panel">
      <div class="login__halo" aria-hidden="true" />
      <slot />
    </section>
  </main>
</template>
