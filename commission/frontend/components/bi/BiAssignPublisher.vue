<script setup lang="ts">
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { UserPlus } from 'lucide-vue-next'
import BiSelect from './BiSelect.vue'
import BiDialog from './BiDialog.vue'
import { api } from '~/lib/api/client'
import { errorMessage } from '~/lib/feedback'
import { toast } from '~/stores/toast'

// Gán Publisher (owner, 2026-11-01: "đáng lẽ ra cái này là phải bấm vào gán và nó hiện ra popup hỏi mới đúng"): the
// page only shows how many cases are chosen and a Gán Publisher button; the dialog asks to whom, shows the cases with
// their current Publisher, an optional reason, and confirms. A case whose commission was paid out is refused.
type Picked = { id: string; order: string; current: string }
const props = defineProps<{ ids: string[]; cases?: Picked[] }>(), emit = defineEmits<{ assigned: [] }>()
const owner = useBiOwner(), client = useQueryClient()
const open = ref(false), publisher = ref(''), reason = ref(''), busy = ref(false)
const people = useQuery({ queryKey: computed(() => ['/api/v1/tenant/reconcile/publishers', owner.value]), queryFn: () => api<{ data: { id: string; name: string; code: string }[] }>('/api/v1/tenant/reconcile/publishers'), enabled: open })
const moved = computed(() => (props.cases || []).filter(c => c.current).length)
const target = computed(() => people.data.value?.data.find(p => p.id === publisher.value))
function start() { publisher.value = ''; reason.value = ''; open.value = true }
async function assign() {
  if (!publisher.value || !props.ids.length) return
  busy.value = true
  try {
    const result = await api<{ data: { updated: number } }>('/api/v1/tenant/reconcile/assign', { method: 'POST', body: { publisher_id: publisher.value, conversion_ids: props.ids, reason: reason.value.trim() } })
    await client.invalidateQueries({ predicate: q => ['reconcile', 'finance/statements', 'conversions', 'leads', 'member-statements'].some(k => String(q.queryKey[0]).includes(k)) })
    toast({ tone: 'success', title: `Đã gán ${result.data.updated} case cho ${target.value?.name || ''}` })
    open.value = false
    emit('assigned')
  } catch (e) {
    toast({ tone: 'error', title: errorMessage(e, 'Không gán được') })
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="ids.length" class="bi-assign">
    <span><b>{{ ids.length }}</b> case được chọn<template v-if="moved"> · {{ moved }} case đang có Publisher</template></span>
    <button type="button" class="pay-btn" :disabled="ids.length > 500" @click="start"><UserPlus :size="14" /> Gán Publisher</button>
    <span v-if="ids.length > 500" class="bi-muted">Chọn tối đa 500 case mỗi lượt.</span>
  </div>
  <BiDialog v-if="open" :title="`Gán Publisher cho ${ids.length} case`" sub="Chọn người nhận case. Hoa hồng chưa chi của các case đi theo người mới; case đã chi hoa hồng không gán lại được. Mọi lần gán đều ghi vào Lịch sử gán Publisher." :busy="busy" @close="open = false">
    <div class="frm as-frm">
      <label>Publisher nhận case *<BiSelect v-model="publisher" label="Publisher nhận case" placeholder="Tìm tên hoặc mã Publisher" :options="(people.data.value?.data || []).map(p => ({ value: p.id, label: `${p.code || ''} · ${p.name}` }))" /></label>
      <label>Lý do (không bắt buộc)<input v-model="reason" maxlength="500" placeholder="VD: Đối tác trỏ nhầm link" /></label>
    </div>
    <p v-if="people.isError.value" class="bi-notice is-error" role="alert">{{ (people.error.value as Error).message }}</p>
    <div v-if="cases?.length" class="as-list">
      <table class="v-table"><thead><tr><th>Mã case</th><th>Publisher hiện tại</th><th>Sau khi gán</th></tr></thead>
        <tbody><tr v-for="c in cases.slice(0, 50)" :key="c.id"><td>{{ c.order }}</td><td>{{ c.current || 'Chưa gán' }}</td><td><b>{{ target?.name || '—' }}</b></td></tr>
          <tr v-if="cases.length > 50"><td colspan="3" class="bi-muted">… và {{ cases.length - 50 }} case khác</td></tr></tbody></table>
    </div>
    <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="open = false">Hủy</button><button type="button" class="pay-btn" :disabled="busy || !publisher" @click="assign">{{ moved ? 'Gán lại' : 'Gán' }} {{ ids.length }} case</button></template>
  </BiDialog>
</template>

<style>
.bi-assign { display: flex; align-items: center; gap: 12px; padding: 8px 12px; background: #DEECF9; border: 1px solid #C7E0F4; flex-wrap: wrap; }
.as-frm { grid-template-columns: 1fr !important; }
.as-list { max-height: 280px; overflow: auto; margin-top: 12px; border: 1px solid #edebe9; }
</style>
