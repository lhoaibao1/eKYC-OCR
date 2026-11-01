<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { CheckCircle2, CircleAlert, Globe, Link2, Plus, Save, Trash2, Webhook, Workflow } from "lucide-vue-next"
import type { Component } from "vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { domainConfigKey, type DomainBases } from "~/composables/useDomainBases"

// Settings → Tên miền: the domains for tracking links, for postback + API, and one reserved for later endpoints.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Entry = { host: string; primary: boolean; note: string }
type Kind = "link" | "postback" | "endpoint"
type Config = Record<Kind, Entry[]>
type Data = { bases: DomainBases; config?: Config }
type Check = { host: string; dns: boolean; https: boolean; here: boolean; message: string; ips?: string[] }

const client = useQueryClient()
const query = useQuery({ queryKey: domainConfigKey, queryFn: () => api<{ data: Data }>("/api/v1/tenant/domain-config") })
const draft = ref<Config>({ link: [], postback: [], endpoint: [] })
watch(() => query.data.value?.data.config, (c) => {
  if (c) draft.value = { link: (c.link ?? []).map((x) => ({ ...x })), postback: (c.postback ?? []).map((x) => ({ ...x })), endpoint: (c.endpoint ?? []).map((x) => ({ ...x })) }
}, { immediate: true })
const saved = computed(() => JSON.stringify(query.data.value?.data.config ?? { link: [], postback: [], endpoint: [] }))
const dirty = computed(() => JSON.stringify(draft.value) !== saved.value)
const appHost = computed(() => (query.data.value?.data.bases.app ?? "").replace(/^https?:\/\//, ""))

const kinds: { key: Kind; icon: Component; title: string; text: string; example: string; sample: (h: string) => string; max: number }[] = [
  { key: "link", icon: Link2, title: "Domain tạo link", text: "Link Publisher chia sẻ. Có nhiều domain thì chọn một cái chính để tạo link mới; link cũ trên domain khác vẫn chạy.", example: "go.3rdvn.io.vn", sample: (h) => `https://${h}/t/9f3a1c2b`, max: 10 },
  { key: "postback", icon: Webhook, title: "Domain postback + API", text: "Đối tác báo đơn và gọi API về đây. Thường 1–2 domain; domain chính được dùng khi tạo link postback.", example: "pb.3rdvn.io.vn", sample: (h) => `https://${h}/api/v1/postbacks/<token>?click_id=…`, max: 5 },
  { key: "endpoint", icon: Workflow, title: "Domain endpoint", text: "Để dành cho sau này. Lưu trước được, hiện chưa tính năng nào dùng.", example: "api.3rdvn.io.vn", sample: (h) => `https://${h}/…`, max: 5 },
]
function add(k: Kind) {
  draft.value[k].push({ host: "", primary: !draft.value[k].length, note: "" })
}
function makePrimary(k: Kind, i: number) {
  draft.value[k].forEach((d, j) => (d.primary = i === j))
}
function remove(k: Kind, i: number) {
  const wasPrimary = draft.value[k][i]?.primary
  draft.value[k].splice(i, 1)
  if (wasPrimary && draft.value[k][0]) draft.value[k][0].primary = true
}
const clean = (h: string) => h.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/[/?#].*$/, "")

const saving = ref(false)
async function save() {
  saving.value = true
  try {
    client.setQueryData(domainConfigKey, await api<{ data: Data }>("/api/v1/tenant/domain-config", { method: "PUT", body: draft.value }))
    toast({ tone: "success", title: "Đã lưu tên miền" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
const checks = ref<Record<string, Check | "busy">>({})
async function check(host: string) {
  const h = clean(host)
  if (!h) return
  checks.value[h] = "busy"
  try {
    checks.value[h] = (await api<{ data: Check }>("/api/v1/tenant/domain-config/check", { method: "POST", body: { host: h } })).data
  } catch (err) {
    delete checks.value[h]
    toast({ tone: "error", title: errorMessage(err, "Không kiểm tra được") })
  }
}
const result = (h: string) => checks.value[clean(h)]
</script>
<template>
  <div class="dmp">
    <PhoneHead title="Tên miền" />
    <div class="dmp__top">
      <div>
        <NuxtLink to="/setting" class="dmp__back">← Cài đặt</NuxtLink>
        <h1>Tên miền</h1>
        <p>Domain cho link Publisher, cho đối tác báo đơn / gọi API, và một nhóm để dành. Chưa đặt domain nào thì hệ thống dùng <b>{{ appHost }}</b>.</p>
      </div>
      <Button type="button" :disabled="!dirty || saving" @click="save"><Save :size="15" /> {{ "Lưu" }}</Button>
    </div>

    <section v-for="k in kinds" :key="k.key" class="nova-card dmp__card">
      <header class="dmp__head">
        <span class="dmp__icon"><component :is="k.icon" :size="20" /></span>
        <div>
          <h2>{{ k.title }}</h2>
          <p>{{ k.text }}</p>
        </div>
        <code class="dmp__now">{{ (query.data.value?.data.bases[k.key] ?? "").replace(/^https?:\/\//, "") }}</code>
      </header>

      <p v-if="!draft[k.key].length" class="dmp__empty">Chưa có domain riêng — đang dùng {{ appHost }}.</p>
      <div v-for="(d, i) in draft[k.key]" :key="i" class="dmp__row">
        <label class="dmp__radio" :title="'Domain chính'"><input type="radio" :name="`primary-${k.key}`" :checked="d.primary" @change="makePrimary(k.key, i)" /> Chính</label>
        <Input v-model="d.host" :placeholder="k.example" spellcheck="false" class="dmp__host" />
        <Input v-model="d.note" placeholder="Ghi chú (vd. dùng cho Facebook)" />
        <button type="button" class="dmp__btn" :disabled="!clean(d.host) || result(d.host) === 'busy'" @click="check(d.host)">
          <Globe :size="14" /> Kiểm tra
        </button>
        <button type="button" class="dmp__x" title="Bỏ" @click="remove(k.key, i)"><Trash2 :size="15" /></button>
        <div v-if="result(d.host) && result(d.host) !== 'busy'" class="dmp__check" :class="{ ok: (result(d.host) as Check).here }">
          <CheckCircle2 v-if="(result(d.host) as Check).here" :size="15" /><CircleAlert v-else :size="15" />
          <span>{{ (result(d.host) as Check).message }}</span>
          <small v-if="(result(d.host) as Check).ips?.length">IP: {{ (result(d.host) as Check).ips!.join(", ") }}</small>
        </div>
        <small v-if="clean(d.host)" class="dmp__sample">{{ k.sample(clean(d.host)) }}</small>
      </div>
      <button v-if="draft[k.key].length < k.max" type="button" class="dmp__add" @click="add(k.key)"><Plus :size="15" /> Thêm domain</button>
    </section>

    <section class="nova-card dmp__card dmp__guide">
      <h2>Cách đưa một domain vào chạy</h2>
      <ol>
        <li>Tại nơi quản lý DNS (vd. Cloudflare), tạo bản ghi <b>CNAME</b> cho domain, trỏ về <code>{{ appHost }}</code>. Nếu bật proxy Cloudflare thì để chế độ SSL <b>Full</b>.</li>
        <li>Máy chủ web cần nhận thêm domain này và có chứng chỉ HTTPS. Việc này làm trên máy chủ, ngoài ứng dụng.</li>
        <li>Thêm domain ở trên, bấm <b>Kiểm tra</b>. Khi báo “Tên miền đã chạy về hệ thống này” thì đặt làm domain chính và Lưu.</li>
      </ol>
      <p>Đặt domain chính trước khi trỏ xong thì link mới tạo sẽ chưa mở được, nên kiểm tra trước rồi mới chọn làm chính.</p>
    </section>
  </div>
</template>
<style scoped>
.dmp { display: grid; gap: 16px; max-width: 1080px; }
.dmp :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.dmp__top { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.dmp__top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.dmp__top p { margin: 6px 0 0; max-width: 720px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.dmp__back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.dmp__card { display: grid; gap: 12px; }
.dmp__head { display: grid; grid-template-columns: 40px minmax(0, 1fr) auto; gap: 12px; align-items: start; }
.dmp__head h2, .dmp__guide h2 { margin: 0; font-size: 1.08rem; font-weight: 600; color: inherit; }
.dmp__head p { margin: 4px 0 0; font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.dmp__icon { display: grid; place-items: center; width: 40px; height: 40px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); }
.dmp__now { padding: 4px 10px; border-radius: 999px; background: color-mix(in srgb, currentColor 6%, transparent); font-size: .78rem; white-space: nowrap; }
.dmp__empty { margin: 0; font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.dmp__row { display: grid; grid-template-columns: 84px minmax(0, 1.3fr) minmax(0, 1fr) auto 32px; gap: 8px; align-items: center; padding: 8px 0; border-top: 1px dashed var(--color-border-default); }
.dmp__radio { display: inline-flex; align-items: center; gap: 6px; font-size: .86rem; cursor: pointer; }
.dmp__host, .dmp__host :deep(input) { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .86rem; }
.dmp__btn { display: inline-flex; align-items: center; gap: 6px; height: 36px; padding: 0 12px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .84rem; cursor: pointer; white-space: nowrap; }
.dmp__btn:disabled { opacity: .5; cursor: default; }
.dmp__x { display: inline-grid; place-items: center; width: 32px; height: 32px; border: 0; border-radius: 8px; background: transparent; color: #dc2626; cursor: pointer; }
.dmp__check { grid-column: 2 / -1; display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: .84rem; color: #b45309; }
.dmp__check.ok { color: #15803d; }
.dmp__check small { color: var(--hub-muted, var(--color-body-subtle)); }
.dmp__sample { grid-column: 2 / -1; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .76rem; color: var(--hub-muted, var(--color-body-subtle)); word-break: break-all; }
.dmp__add { justify-self: start; display: inline-flex; align-items: center; gap: 6px; padding: 7px 14px; border: 1px dashed var(--color-border-default); border-radius: 999px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .88rem; cursor: pointer; }
.dmp__guide ol { margin: 0; padding-left: 20px; display: grid; gap: 6px; font-size: .9rem; line-height: 1.55; }
.dmp__guide p { margin: 0; font-size: .84rem; color: var(--hub-muted, var(--color-body-subtle)); }
.dmp__guide code { padding: 1px 6px; border-radius: 5px; background: color-mix(in srgb, currentColor 7%, transparent); }
.dmp__spin { animation: dmp-spin 1s linear infinite; }
@keyframes dmp-spin { to { transform: rotate(360deg); } }
@media (max-width: 760px) {
  .dmp__head { grid-template-columns: 40px minmax(0, 1fr); }
  .dmp__now { grid-column: 2; justify-self: start; }
  .dmp__row { grid-template-columns: minmax(0, 1fr) auto 32px; }
  .dmp__row > :nth-child(3) { grid-column: 1 / -1; grid-row: 3; }
  .dmp__radio { grid-column: 1 / -1; }
  .dmp__check, .dmp__sample { grid-column: 1 / -1; }
}
</style>
