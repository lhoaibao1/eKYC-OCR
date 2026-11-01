<script setup lang="ts">
// Comments and stars on a campaign. Anyone who sees the campaign may comment and reply; only members accepted on the
// campaign may rate it (one rating each), so the stars in the catalog are real.
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { CornerDownRight, MessageSquare, Send, Star, Trash2 } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

const props = defineProps<{ campaignId: string }>()
type Comment = { id: string; parent_id: string; body: string; created_at: number; author: string; avatar_url: string; stars: number; mine: boolean; can_delete: boolean }
type Data = { comments: Comment[]; rating: { avg: number; count: number }; my_stars: number; can_rate: boolean }

const client = useQueryClient()
const key = computed(() => ["/api/v1/campaigns", props.campaignId, "comments"])
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: Data }>(`/api/v1/campaigns/${props.campaignId}/comments`) })
const data = computed(() => query.data.value?.data)
const roots = computed(() => (data.value?.comments ?? []).filter((c) => !c.parent_id).reverse()) // newest first
const replies = (id: string) => (data.value?.comments ?? []).filter((c) => c.parent_id === id)

const text = ref("")
const replyTo = ref("")
const replyText = ref("")
const busy = ref(false)
async function send(parent = "") {
  const body = (parent ? replyText.value : text.value).trim()
  if (!body) return
  busy.value = true
  try {
    client.setQueryData(key.value, await api<{ data: Data }>(`/api/v1/campaigns/${props.campaignId}/comments`, { method: "POST", body: { body, parent_id: parent } }))
    if (parent) {
      replyText.value = ""
      replyTo.value = ""
    } else text.value = ""
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gửi được bình luận") })
  } finally {
    busy.value = false
  }
}
async function remove(c: Comment) {
  if (!(await askConfirm({ kind: "delete", title: c.parent_id ? "Xóa trả lời này?" : "Xóa bình luận này (cả các trả lời)?" }))) return
  try {
    client.setQueryData(key.value, await api<{ data: Data }>(`/api/v1/campaigns/${props.campaignId}/comments/${c.id}`, { method: "DELETE" }))
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  }
}
const hover = ref(0)
async function rate(stars: number) {
  try {
    const next = stars === data.value?.my_stars ? 0 : stars // tap the same star again to take the rating back
    client.setQueryData(key.value, await api<{ data: Data }>(`/api/v1/campaigns/${props.campaignId}/rating`, { method: "PUT", body: { stars: next } }))
    client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    toast({ tone: "success", title: next ? `Đã chấm ${next} sao` : "Đã bỏ chấm sao" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không chấm được") })
  }
}
const avg = computed(() => new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 1 }).format(data.value?.rating.avg ?? 0))
function when(unix: number) {
  const d = new Date(unix * 1000)
  const mins = Math.round((Date.now() - d.getTime()) / 60000)
  if (mins < 1) return "vừa xong"
  if (mins < 60) return `${mins} phút trước`
  if (mins < 1440) return `${Math.round(mins / 60)} giờ trước`
  return new Intl.DateTimeFormat("vi-VN", { day: "2-digit", month: "2-digit", year: "numeric" }).format(d)
}
</script>
<template>
  <section class="offer-box cmt">
    <header class="cmt__head">
      <h2><MessageSquare :size="18" /> Đánh giá &amp; bình luận</h2>
      <div class="cmt__summary">
        <template v-if="data?.rating.count">
          <span class="cmt__avg">{{ avg }}</span>
          <span class="cmt__stars" aria-hidden="true"><Star v-for="n in 5" :key="n" :size="16" :class="{ on: n <= Math.round(data.rating.avg) }" /></span>
          <span class="cmt__count">{{ data.rating.count }} lượt đánh giá</span>
        </template>
        <span v-else class="cmt__count">Chưa có đánh giá</span>
      </div>
    </header>

    <div class="cmt__rate">
      <template v-if="data?.can_rate">
        <span>Đánh giá của bạn:</span>
        <span class="cmt__picker" role="radiogroup" aria-label="Chấm sao" @mouseleave="hover = 0">
          <button v-for="n in 5" :key="n" type="button" role="radio" :aria-checked="data.my_stars === n" :aria-label="`${n} sao`" @mouseenter="hover = n" @click="rate(n)">
            <Star :size="22" :class="{ on: n <= (hover || data.my_stars) }" />
          </button>
        </span>
      </template>
      <span v-else class="cmt__muted">Tham gia chiến dịch để chấm sao. Ai cũng bình luận được.</span>
    </div>

    <form class="cmt__form" @submit.prevent="send()">
      <Textarea v-model="text" rows="2" maxlength="2000" placeholder="Viết bình luận, hỏi đáp về chiến dịch…" />
      <Button type="submit" :disabled="busy || !text.trim()"><Send :size="15" /> Gửi</Button>
    </form>
    <template v-if="query.isPending.value"></template>
    <p v-else-if="!roots.length" class="cmt__muted">Chưa có bình luận nào. Hãy là người đầu tiên.</p>
    <ul v-else class="cmt__list">
      <li v-for="c in roots" :key="c.id">
        <div class="cmt__item">
          <UserAvatar :src="c.avatar_url" :name="c.author" :size="36" />
          <div class="cmt__body">
            <div class="cmt__meta">
              <b>{{ c.author }}</b>
              <span v-if="c.stars" class="cmt__given"><Star :size="12" class="on" /> {{ c.stars }}</span>
              <time>{{ when(c.created_at) }}</time>
            </div>
            <p>{{ c.body }}</p>
            <div class="cmt__acts">
              <button type="button" @click="replyTo = replyTo === c.id ? '' : c.id; replyText = ''">Trả lời</button>
              <button v-if="c.can_delete" type="button" class="cmt__del" @click="remove(c)"><Trash2 :size="13" /> Xóa</button>
            </div>
          </div>
        </div>
        <ul v-if="replies(c.id).length || replyTo === c.id" class="cmt__replies">
          <li v-for="r in replies(c.id)" :key="r.id" class="cmt__item">
            <UserAvatar :src="r.avatar_url" :name="r.author" :size="30" />
            <div class="cmt__body">
              <div class="cmt__meta"><b>{{ r.author }}</b><time>{{ when(r.created_at) }}</time></div>
              <p>{{ r.body }}</p>
              <div class="cmt__acts">
                <button v-if="r.can_delete" type="button" class="cmt__del" @click="remove(r)"><Trash2 :size="13" /> Xóa</button>
              </div>
            </div>
          </li>
          <li v-if="replyTo === c.id">
            <form class="cmt__form cmt__form--reply" @submit.prevent="send(c.id)">
              <CornerDownRight :size="16" class="cmt__arrow" />
              <Textarea v-model="replyText" rows="1" maxlength="2000" :placeholder="`Trả lời ${c.author}…`" />
              <Button type="submit" size="sm" :disabled="busy || !replyText.trim()">Gửi</Button>
            </form>
          </li>
        </ul>
      </li>
    </ul>
  </section>
</template>
<style scoped>
.cmt { display: grid; gap: 14px; }
.cmt__head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; }
.cmt__head h2 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 1.15rem; font-weight: 700; color: var(--of-text, inherit) !important; }
.cmt__summary { display: flex; align-items: center; gap: 8px; }
.cmt__avg { font-size: 1.4rem; font-weight: 700; }
.cmt__stars { display: inline-flex; gap: 2px; }
.cmt :deep(svg) { display: inline-block !important; }
.cmt :deep(.lucide-star) { color: #d1d5db; }
.cmt :deep(.lucide-star.on) { color: #f59e0b; fill: #f59e0b; }
.cmt__count, .cmt__muted { color: var(--of-muted, #6b7280); font-size: .88rem; }
.cmt__muted { margin: 0; }
.cmt__rate { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; font-size: .92rem; }
.cmt__picker { display: inline-flex; gap: 2px; }
.cmt__picker button { display: grid; place-items: center; padding: 2px; border: 0; background: transparent; cursor: pointer; }
.cmt__form { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 10px; align-items: end; }
.cmt__form--reply { grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; }
.cmt__arrow { color: var(--of-muted, #6b7280); }
.cmt__list, .cmt__replies { list-style: none; margin: 0; padding: 0; display: grid; gap: 14px; }
.cmt__replies { margin: 10px 0 0 46px; padding-left: 14px; border-left: 2px solid var(--of-line, #e4e1f0); gap: 10px; }
.cmt__item { display: flex; gap: 10px; align-items: flex-start; }
.cmt__body { flex: 1; min-width: 0; }
.cmt__body p { margin: 4px 0 0; white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.55; }
.cmt__meta { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; font-size: .9rem; }
.cmt__meta time { color: var(--of-muted, #6b7280); font-size: .8rem; }
.cmt__given { display: inline-flex; align-items: center; gap: 2px; font-size: .8rem; color: #b45309; }
.cmt__acts { display: flex; gap: 12px; margin-top: 4px; }
.cmt__acts button { display: inline-flex; align-items: center; gap: 4px; padding: 0; border: 0; background: transparent; color: var(--of-muted, #6b7280); font: inherit; font-size: .82rem; cursor: pointer; }
.cmt__acts button:hover { color: var(--of-accent, #6d4aff); }
.cmt__acts .cmt__del:hover { color: #dc2626; }
</style>
