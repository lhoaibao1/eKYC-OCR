<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { BellRing, RotateCcw, Save, Send } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Settings → Zalo Bot: the bot connection and which notifications it sends, with what text and to whom.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Event = { key: string; group: "member" | "manager"; label: string; when: string; default_template: string; vars: { key: string; label: string }[]; enabled: boolean; title: string; template: string; roles: string[] }
type Data = { events: Event[]; roles: { code: string; name: string }[] }

const client = useQueryClient()
const key = ["/api/v1/tenant/zalo-notify"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Data }>("/api/v1/tenant/zalo-notify") })
const draft = ref<Record<string, { enabled: boolean; title: string; template: string; roles: string[] }>>({})
watch(() => query.data.value?.data, (d) => {
  if (!d) return
  draft.value = Object.fromEntries(d.events.map((e) => [e.key, { enabled: e.enabled, title: e.title ?? "", template: e.template, roles: [...e.roles] }]))
}, { immediate: true })
const groups = computed(() => [
  { key: "member", title: "Gửi cho thành viên liên quan", hint: "Người có đơn, được duyệt, được trả lời… nhận tin về chính họ." },
  { key: "manager", title: "Gửi cho quản lý", hint: "Chọn vai trò nhận tin. Chỉ người đã liên kết Zalo mới nhận được." },
].map((g) => ({ ...g, events: (query.data.value?.data.events ?? []).filter((e) => e.group === g.key) })))
const dirty = computed(() => {
  const d = query.data.value?.data
  if (!d) return false
  return d.events.some((e) => {
    const x = draft.value[e.key]
    return x && (x.enabled !== e.enabled || x.template !== e.template || x.title !== (e.title ?? "") || x.roles.join() !== e.roles.join())
  })
})
const open = ref("")
const saving = ref(false)
async function save() {
  saving.value = true
  try {
    client.setQueryData(key, await api<{ data: Data }>("/api/v1/tenant/zalo-notify", { method: "PUT", body: draft.value }))
    toast({ tone: "success", title: "Đã lưu cấu hình thông báo" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
function insertVar(k: string, v: string) {
  const el = document.getElementById(`tpl-${k}`) as HTMLTextAreaElement | null
  const x = draft.value[k]!
  const token = `{{${v}}}`
  if (!el) return void (x.template += token)
  const s = el.selectionStart ?? x.template.length
  const e = el.selectionEnd ?? s
  x.template = x.template.slice(0, s) + token + x.template.slice(e)
  nextTick(() => { el.focus(); el.selectionStart = el.selectionEnd = s + token.length })
}
function toggleRole(k: string, code: string) {
  const roles = draft.value[k]!.roles
  const i = roles.indexOf(code)
  if (i >= 0) roles.splice(i, 1)
  else roles.push(code)
}
const testing = ref("")
async function test(e: Event) {
  testing.value = e.key
  try {
    await api("/api/v1/tenant/zalo-notify/test", { method: "POST", body: { key: e.key, template: draft.value[e.key]?.template } })
    toast({ tone: "success", title: "Đã gửi thử vào Zalo của bạn", description: "Tin thử dùng dữ liệu mẫu." })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Chưa gửi được") })
  } finally {
    testing.value = ""
  }
}
// Preview: variables filled with sample values, **bold** shown bold.
const sample: Record<string, string> = { chien_dich: "VIB Max Card", ma_don: "DH123456", hoa_hong: "804.000 đ", so_tien: "2.450.000 đ", ten: "Nguyễn Văn A", email: "nguyenvana@example.com", ly_do: "Ảnh mặt trước bị lóa", thuong_hieu: "3RDHub Vietnam", link: "https://app.3rdvn.io.vn", nguoi_tra_loi: "Trần B", noi_dung: "Chiến dịch này duyệt trong 2 ngày nhé.", ma_phieu: "LO-0001" }
function preview(tpl: string) {
  const text = tpl.replace(/\{\{(\w+)\}\}/g, (_, k) => sample[k] ?? `{{${k}}}`)
  const esc = text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;")
  return esc.replace(/\*\*(.+?)\*\*/g, "<b>$1</b>").replace(/(^|\s)_(.+?)_(?=\s|$)/g, "$1<i>$2</i>").replace(/\n/g, "<br>")
}
</script>
<template>
  <div class="zbp">
    <PhoneHead title="Zalo Bot" />
    <div class="zbp__top">
      <div>
        <NuxtLink to="/setting" class="zbp__back">← Cài đặt</NuxtLink>
        <h1>Nội dung thông báo</h1>
        <p>Thông báo nào được gửi, tiêu đề và nội dung ra sao, gửi cho ai — dùng chung cho thông báo trong app, trên điện thoại (PWA) và Zalo.</p>
      </div>
      <Button type="button" :disabled="!dirty || saving" @click="save"><Save :size="15" /> {{ "Lưu thông báo" }}</Button>
    </div>

    <ZaloBotCard />
    <ZaloOACard />

    <LoadingState v-if="query.isPending.value" />
    <section v-for="g in groups" v-else :key="g.key" class="nova-card zbp__group">
      <header><h2><BellRing :size="18" /> {{ g.title }}</h2><p>{{ g.hint }}</p></header>
      <article v-for="e in g.events" :key="e.key" class="zbp__ev" :class="{ 'is-off': !draft[e.key]?.enabled }">
        <div class="zbp__row">
          <button type="button" role="switch" class="zbp__switch" :aria-checked="draft[e.key]?.enabled" :aria-label="`Bật ${e.label}`" @click="draft[e.key]!.enabled = !draft[e.key]!.enabled"><span /></button>
          <div class="zbp__info">
            <b>{{ e.label }}</b>
            <small>{{ e.when }}</small>
          </div>
          <button type="button" class="zbp__link" @click="open = open === e.key ? '' : e.key">{{ open === e.key ? "Thu gọn" : "Sửa nội dung" }}</button>
        </div>
        <div v-if="e.group === 'manager'" class="zbp__roles">
          <span>Gửi cho:</span>
          <label v-for="r in query.data.value?.data.roles ?? []" :key="r.code" class="zbp__chip" :class="{ on: draft[e.key]?.roles.includes(r.code) }">
            <input type="checkbox" :checked="draft[e.key]?.roles.includes(r.code)" @change="toggleRole(e.key, r.code)" />{{ r.name }}
          </label>
          <em v-if="!draft[e.key]?.roles.length" class="zbp__warn">Chưa chọn ai — sẽ không gửi</em>
        </div>
        <div v-if="open === e.key" class="zbp__edit">
          <label class="zbp__title"><span>Tiêu đề (trong app và trên điện thoại) — để trống thì dùng “{{ e.label }}”</span><input v-model="draft[e.key]!.title" type="text" maxlength="120" :placeholder="e.label" /></label>
          <div class="zbp__vars">
            <span>Chèn:</span>
            <button v-for="v in e.vars" :key="v.key" type="button" @click="insertVar(e.key, v.key)">{{ v.label }}</button>
          </div>
          <div class="zbp__cols">
            <textarea :id="`tpl-${e.key}`" v-model="draft[e.key]!.template" rows="5" maxlength="1500" />
            <div class="zbp__preview"><span>Xem trước</span><p v-html="preview(draft[e.key]!.template)" /></div>
          </div>
          <p class="zbp__hint">Viết <code>**chữ đậm**</code>, <code>_nghiêng_</code>; xuống dòng giữ nguyên.</p>
          <div class="zbp__actions">
            <button type="button" class="zbp__link" @click="draft[e.key]!.template = e.default_template"><RotateCcw :size="13" /> Về mặc định</button>
            <Button type="button" variant="outline" size="sm" :disabled="testing === e.key" @click="test(e)"><Send :size="13" /> Gửi thử cho tôi</Button>
          </div>
        </div>
      </article>
    </section>
  </div>
</template>
<style scoped>
.zbp { display: grid; gap: 16px; }
.zbp__top { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.zbp__top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.zbp__top p { margin: 6px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.zbp__back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.zbp :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.zbp__group { display: grid; gap: 4px; }
.zbp__group header h2 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 1.08rem; font-weight: 600; color: inherit; }
.zbp__group header p { margin: 4px 0 8px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .86rem; }
.zbp__ev { display: grid; gap: 8px; padding: 12px 0; border-top: 1px solid var(--color-border-default); }
.zbp__ev.is-off .zbp__info { opacity: .55; }
.zbp__row { display: flex; align-items: center; gap: 12px; }
.zbp__info { flex: 1; min-width: 0; display: grid; gap: 2px; }
.zbp__info small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .82rem; }
.zbp__switch { position: relative; flex: none; width: 40px; height: 22px; border: 0; border-radius: 999px; background: var(--color-border-default, #d4d4d8); cursor: pointer; transition: background .2s; }
.zbp__switch span { position: absolute; top: 3px; left: 3px; width: 16px; height: 16px; border-radius: 50%; background: #fff; transition: transform .2s; }
.zbp__switch[aria-checked="true"] { background: var(--hub-accent, #6d4aff); }
.zbp__switch[aria-checked="true"] span { transform: translateX(18px); }
.zbp__link { display: inline-flex; align-items: center; gap: 4px; border: 0; padding: 0; background: none; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .84rem; cursor: pointer; }
.zbp__roles { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-left: 52px; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.zbp__chip { display: inline-flex; align-items: center; padding: 3px 10px; border: 1px solid var(--color-border-default); border-radius: 999px; cursor: pointer; color: inherit; }
.zbp__chip input { display: none; }
.zbp__chip.on { background: var(--hub-accent, #6d4aff); border-color: transparent; color: #fff; }
.zbp__warn { color: #d97706; font-style: normal; }
.zbp__edit { display: grid; gap: 8px; margin-left: 52px; }
.zbp__vars { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.zbp__vars button { padding: 2px 9px; border: 1px dashed var(--hub-accent, #6d4aff); border-radius: 999px; background: transparent; color: var(--hub-accent, #6d4aff); font: inherit; font-size: .8rem; cursor: pointer; }
.zbp__cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 12px; }
.zbp__title { display: grid; gap: 4px; margin-bottom: 10px; font-size: .82rem; color: var(--color-body-subtle, #6b7280); }
.zbp__title input { width: 100%; height: 38px; padding: 0 12px; border: 1px solid var(--color-border-default); border-radius: 10px; background: transparent; color: inherit; font: inherit; font-size: .92rem; }
.zbp__cols textarea { width: 100%; min-height: 120px; padding: 10px 12px; border: 1px solid var(--color-border-default); border-radius: 10px; background: transparent; color: inherit; font: inherit; font-size: .9rem; resize: vertical; }
.zbp__preview { padding: 10px 12px; border-radius: 10px; background: color-mix(in srgb, #0068ff 7%, transparent); font-size: .9rem; }
.zbp__preview span { display: block; margin-bottom: 4px; font-size: .74rem; font-weight: 600; letter-spacing: .04em; text-transform: uppercase; color: #0068ff; }
.zbp__preview p { margin: 0; line-height: 1.55; overflow-wrap: anywhere; }
.zbp__hint { margin: 0; font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle)); }
.zbp__hint code { font-size: .78rem; padding: 0 4px; border-radius: 4px; background: color-mix(in srgb, currentColor 8%, transparent); }
.zbp__actions { display: flex; justify-content: space-between; align-items: center; }
@media (max-width: 760px) { .zbp__cols { grid-template-columns: minmax(0, 1fr); } .zbp__roles, .zbp__edit { margin-left: 0; } }
</style>
