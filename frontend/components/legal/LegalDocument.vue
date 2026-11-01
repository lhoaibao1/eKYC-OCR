<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

// A public legal page (privacy policy, terms). Plain text from the API: blank lines split paragraphs,
// "## " starts a heading and "- " a bullet.
const props = defineProps<{ kind: "privacy" | "terms" }>()
const look = useAppearance()
const logo = computed(() => look.data.value?.data.sidebar_logo_url || look.data.value?.data.logo_url || "")
const brand = computed(() => look.data.value?.data.product_name || "3RDHub Vietnam")
const query = useQuery({
  queryKey: ["legal", props.kind],
  queryFn: () => api<{ data: { title: string; body: string; updated_at: string } }>(`/api/v1/legal/${props.kind}`),
})
type Block = { type: "h"; text: string } | { type: "p"; text: string } | { type: "ul"; items: string[] }
const blocks = computed<Block[]>(() => {
  const out: Block[] = []
  for (const chunk of (query.data.value?.data.body || "").replace(/\r\n/g, "\n").split(/\n\s*\n/)) {
    let para: string[] = []
    const flush = () => {
      if (para.length) out.push({ type: "p", text: para.join(" ") })
      para = []
    }
    for (const line of chunk.split("\n").map((l) => l.trim()).filter(Boolean)) {
      if (line.startsWith("## ")) {
        flush()
        out.push({ type: "h", text: line.slice(3) })
      } else if (line.startsWith("- ")) {
        flush()
        const last = out[out.length - 1]
        if (last?.type === "ul") last.items.push(line.slice(2))
        else out.push({ type: "ul", items: [line.slice(2)] })
      } else para.push(line)
    }
    flush()
  }
  return out
})
useHead(() => ({ title: `${query.data.value?.data.title || ""} · ${brand.value}` }))
</script>
<template>
  <div class="legal">
    <header class="legal__bar">
      <NuxtLink to="/auth/login" class="legal__brand">
        <img v-if="logo" :src="logo" :alt="brand" />
        <span v-else>{{ brand }}</span>
      </NuxtLink>
      <nav>
        <NuxtLink to="/privacy">Chính sách bảo mật</NuxtLink>
        <NuxtLink to="/terms">Điều khoản sử dụng</NuxtLink>
        <NuxtLink to="/auth/login" class="legal__login">Đăng nhập</NuxtLink>
      </nav>
    </header>
    <main class="legal__doc">
      <template v-if="query.isPending.value"></template>
      <template v-else-if="query.data.value">
        <h1>{{ query.data.value.data.title }}</h1>
        <p v-if="query.data.value.data.updated_at" class="legal__muted">Cập nhật: {{ query.data.value.data.updated_at }}</p>
        <template v-for="(b, i) in blocks" :key="i">
          <h2 v-if="b.type === 'h'">{{ b.text }}</h2>
          <ul v-else-if="b.type === 'ul'"><li v-for="(it, j) in b.items" :key="j">{{ it }}</li></ul>
          <p v-else>{{ b.text }}</p>
        </template>
      </template>
      <p v-else class="legal__muted">Không tải được trang.</p>
    </main>
  </div>
</template>
<style scoped>
.legal { min-height: 100dvh; background: #f5f6fb; color: #1f2540; }
.legal__bar { position: sticky; top: 0; z-index: 2; display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 10px clamp(16px, 5vw, 64px); background: rgba(255, 255, 255, .92); backdrop-filter: blur(10px); border-bottom: 1px solid #e3e6ef; }
.legal__brand img { height: 44px; display: block; }
.legal__brand span { font-weight: 700; color: #0d2a66; }
.legal__bar nav { display: flex; align-items: center; gap: 18px; font-size: .9rem; }
.legal__bar a { color: #4a5272; text-decoration: none; }
.legal__bar a.router-link-active { color: #0d2a66; font-weight: 600; }
.legal__login { padding: 7px 14px; border-radius: 999px; background: #0d2a66; color: #fff !important; }
.legal__doc { max-width: 780px; margin: 32px auto 64px; padding: clamp(24px, 4vw, 48px); background: #fff; border: 1px solid #e3e6ef; border-radius: 20px; line-height: 1.7; }
.legal .legal__doc h1 { margin: 0; font-size: 1.9rem; font-weight: 750; color: #0f1733; }
.legal .legal__doc h2 { margin: 28px 0 8px; font-size: 1.15rem; font-weight: 700; color: #0f1733; }
.legal__doc p { margin: 0 0 12px; }
.legal__doc ul { margin: 0 0 12px; padding-left: 22px; list-style: disc; }
.legal__doc li { margin: 4px 0; display: list-item; list-style: disc; }
.legal__muted { color: #7a819c; font-size: .9rem; }
</style>
