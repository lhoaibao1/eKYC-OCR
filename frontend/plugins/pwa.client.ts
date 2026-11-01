import { capturePwa } from "~/composables/usePwa"

// Registered first thing so the install prompt Chrome fires right after load is not missed.
export default defineNuxtPlugin(() => {
  capturePwa()
})
