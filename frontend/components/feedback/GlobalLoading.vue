<script setup lang="ts">
import { useIsFetching } from "@tanstack/vue-query"

// The loading robot, for the moment a page or tab opens with nothing on screen yet. It shows only for fetches
// that start right after a navigation (or at app start) and still have no data after 0.15 s, and it goes away
// the instant that data arrives — never on top of a page that is already showing its data, and never for
// secondary lookups (a dropdown's options, a lazily opened panel) that start later.
const loading = useIsFetching({ predicate: (q) => q.state.data === undefined })
const stage = useStageStore()
const router = useRouter()
let armedUntil = Date.now() + 2000
let showTimer: ReturnType<typeof setTimeout> | undefined
let seq = 0

router.beforeEach(() => {
  armedUntil = Date.now() + 1500
})

function stop() {
  clearTimeout(showTimer)
  showTimer = undefined
  if (seq) stage.hide(seq)
  seq = 0
}

watch(loading, (count) => {
  if (count === 0) return stop()
  if (seq || showTimer || Date.now() > armedUntil) return
  showTimer = setTimeout(() => {
    showTimer = undefined
    if (loading.value === 0 || stage.scene) return
    seq = stage.show({ mood: "loading", title: "Đang tải dữ liệu", text: "Chờ một chút nhé…", bare: true })
    // Never hang over the page: a request that takes this long is the page's own loading state to show.
    const mine = seq
    setTimeout(() => { if (seq === mine) stop() }, 6000)
  }, 150)
})

// A navigation settles once its page has rendered; fetches after that are the page's own business.
router.afterEach(() => {
  setTimeout(() => {
    if (loading.value === 0) armedUntil = 0
  }, 400)
})
</script>
<template><span hidden /></template>
