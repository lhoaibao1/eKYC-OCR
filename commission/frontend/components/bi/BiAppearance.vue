<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

const client = useQueryClient()
const { can } = useAccess()
// Nền trang đăng nhập Đối soát (owner, 2026-10-31): the two Superdesign backgrounds; saved on click.
const lookQ = useQuery({ queryKey: ["/api/v1/doisoat/look"], queryFn: () => api<{ data: { login: "classic" | "night" | "light" } }>("/api/v1/doisoat/look") })
const LOOKS = [{ key: "classic" as const, title: "Mặc định", hint: "Kiểu đăng nhập Power BI sáng, như ban đầu" }, { key: "night" as const, title: "Đêm", hint: "Nền navy, biểu đồ cột và đường xu hướng" }, { key: "light" as const, title: "Sáng", hint: "Dải navy chéo trên nền sổ cái sáng" }]
async function setLook(login: "classic" | "night" | "light") {
  if (lookQ.data.value?.data.login === login) return
  try {
    await api("/api/v1/tenant/doisoat/look", { method: "PUT", body: { login } })
    await client.invalidateQueries({ queryKey: ["/api/v1/doisoat/look"] })
    toast({ tone: "success", title: `Đã đổi nền đăng nhập sang ${{ classic: "Mặc định", night: "Đêm", light: "Sáng" }[login]}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đổi được nền") })
  }
}
</script>

<template>
  <div class="bi-page">
    <section class="v">
      <header class="v-h"><h4>Giao diện trang đăng nhập</h4></header>
      <div class="looks">
        <button v-for="l in LOOKS" :key="l.key" type="button" class="look" :class="[`look--${l.key}`,{ 'is-on': (lookQ.data.value?.data.login || 'classic') === l.key }]" :disabled="!can('settings.manage')" :aria-pressed="(lookQ.data.value?.data.login || 'classic') === l.key" @click="setLook(l.key)">
          <span class="look__thumb" aria-hidden="true"><i /></span><b>{{ l.title }}</b><small>{{ l.hint }}</small>
        </button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.looks{display:grid;grid-template-columns:repeat(3,minmax(0,220px));gap:12px}
.look--classic .look__thumb{background:radial-gradient(ellipse at 20% 25%,#dae7eb,transparent 55%),#f0f0ed}
.look--classic .look__thumb i{border-radius:0;box-shadow:0 2px 6px #0003}
.look{display:grid;align-content:start;gap:4px;padding:10px;border:1px solid #E1DFDD;border-radius:2px;background:#fff;text-align:left;cursor:pointer;font:inherit;color:#252423}
.look:hover:not(:disabled){border-color:#8A8886}.look.is-on{border:2px solid #118DFF;padding:9px}
.look small{color:#605E5C}
.look__thumb{position:relative;display:block;height:96px;border-radius:2px;overflow:hidden}
.look--night .look__thumb{background:linear-gradient(160deg,#0a2160,#040f2b)}
.look--night .look__thumb::after{content:"";position:absolute;left:8%;right:8%;bottom:0;height:45%;background:repeating-linear-gradient(90deg,#2a5bd088 0 9%,transparent 9% 12%)}
.look--light .look__thumb{background:#f3f5fa}
.look--light .look__thumb::before{content:"";position:absolute;inset:0 0 auto 0;height:50%;background:#0B2A6F;clip-path:polygon(0 0,100% 0,100% 70%,0 100%)}
.look__thumb i{position:absolute;left:35%;right:35%;top:24%;bottom:18%;background:#fff;border-radius:4px;box-shadow:0 4px 12px #0003}
</style>
