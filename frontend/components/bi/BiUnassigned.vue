<script setup lang="ts">
import BiPager from './BiPager.vue'
import BiAssignPublisher from './BiAssignPublisher.vue'
import BiSelect from './BiSelect.vue'
import BiSkeleton from './BiSkeleton.vue'
import BiCaseDetail from './BiCaseDetail.vue'
import BiColumns from './BiColumns.vue'
import { useMyColumns } from '~/composables/useMyColumns'
import { full, day } from '~/lib/bi'

// Gán Publisher (owner, 2026-11-01: "gán đơn cho Publisher là hiển thị hết case lên luôn chứ, rồi t muốn gán cho ai
// thì kệ t"): every case of the report, assigned or not; pick any and give them to anyone. A move needs no reason
// (one can be written); a case whose commission was paid out is refused by the server. A row opens the case with its
// Lịch sử gán Publisher.
const { data, query } = useReconciliation(), search = ref(''), campaign = ref(''), state = ref(''), page = ref(1), size = ref(50), picked = ref<string[]>([])
const STATES = [{ value: 'none', label: 'Chưa gán Publisher' }, { value: 'set', label: 'Đã có Publisher' }]
const rows = computed(() => (data.value?.rows || []).filter(r => (!state.value || (state.value === 'none' ? !r.sale_id : !!r.sale_id)) && (!campaign.value || r.campaign_code === campaign.value) && `${r.order} ${r.campaign_code} ${r.project_name} ${r.sale_name || ''}`.toLocaleLowerCase('vi').includes(search.value.toLocaleLowerCase('vi'))))
const visible = computed(() => rows.value.slice((page.value - 1) * size.value, page.value * size.value))
const pickedCases = computed(() => (data.value?.rows || []).filter(r => picked.value.includes(r.id)).map(r => ({ id: r.id, order: r.order, current: r.sale_id ? r.sale_name : '' })))
watch([search, campaign, state, size], () => { page.value = 1; picked.value = [] })
watch(rows, list => { page.value = Math.min(page.value, Math.max(1, Math.ceil(list.length / size.value))); const ids = new Set(list.map(r => r.id)); picked.value = picked.value.filter(id => ids.has(id)) })
function pickAll() { picked.value = visible.value.every(r => picked.value.includes(r.id)) ? picked.value.filter(id => !visible.value.some(r => r.id === id)) : [...new Set([...picked.value, ...visible.value.map(r => r.id)])] }
const unassigned = computed(() => (data.value?.rows || []).filter(r => !r.sale_id).length)
const openRow = ref<any>(null)
// Columns each person picks for themselves (owner, 2026-11-07: "làm tất cả các modules"); the checkbox stays fixed.
const uaCols = useMyColumns('ds.unassigned', [
  { key: 'order', label: 'Mã case', required: true },
  { key: 'sale', label: 'Publisher hiện tại' },
  { key: 'project', label: 'Dự án' },
  { key: 'campaign', label: 'Chiến dịch' },
  { key: 'approved_at', label: 'Ngày đối soát' },
  { key: 'sale_amount', label: 'Giá trị đơn', cls: 'n' },
  { key: 'partner_owed', label: 'Đối tác phải trả', cls: 'n' },
])
</script>

<template>
  <div class="bi-page">
    <section class="v v-full">
      <header class="v-h">
        <h4>Gán Publisher · {{ rows.length }} case<small v-if="unassigned" class="bi-muted"> · {{ unassigned }} chưa gán</small></h4>
        <div class="frm-inline">
          <input v-model="search" type="search" class="ua-search" aria-label="Tìm case" placeholder="Tìm mã đơn, dự án, Publisher" />
          <BiSelect v-model="state" label="Tình trạng gán" clearable placeholder="Mọi case" :options="STATES" />
          <BiSelect v-model="campaign" label="Chiến dịch" clearable placeholder="Mọi chiến dịch" :options="(data?.campaigns || []).map(c => ({ value: c.code, label: `${c.code} — ${c.name}` }))" />
          <BiColumns :cols="uaCols" />
        </div>
      </header>
      <BiAssignPublisher :ids="picked" :cases="pickedCases" @assigned="picked = []" />
      <p v-if="query.isError.value" role="alert" class="bi-notice is-error">{{ (query.error.value as Error).message }}</p>
      <BiSkeleton v-else-if="query.isPending.value" kind="table" />
      <div v-else class="v-scroll v-scroll--tall">
        <table class="v-table v-table--sticky">
          <thead><tr><th><input type="checkbox" aria-label="Chọn mọi case trong trang" :checked="!!visible.length && visible.every(r => picked.includes(r.id))" @change="pickAll" /></th><th v-for="c in uaCols.shown" :key="c.key" :class="c.cls">{{ c.label }}</th></tr></thead>
          <tbody>
            <tr v-for="r in visible" :key="r.id" class="row-click" :class="{ 'is-picked': openRow?.id === r.id }" @click="openRow = r">
              <td @click.stop><input v-model="picked" type="checkbox" :value="r.id" :aria-label="`Chọn case ${r.order}`" /></td>
              <template v-for="c in uaCols.shown" :key="c.key">
                <td v-if="c.key === 'order'">{{ r.order }}</td>
                <td v-else-if="c.key === 'sale'"><span v-if="r.sale_id">{{ r.sale_name }}</span><span v-else class="bi-unassigned">Chưa gán</span></td>
                <td v-else-if="c.key === 'project'">{{ r.project_name }}</td>
                <td v-else-if="c.key === 'campaign'">{{ r.campaign_code }}</td>
                <td v-else-if="c.key === 'approved_at'">{{ day(r.approved_at) }}</td>
                <td v-else-if="c.key === 'sale_amount'" class="n">{{ full(r.sale_amount) }}</td>
                <td v-else-if="c.key === 'partner_owed'" class="n">{{ full(r.partner_owed || 0) }}</td>
              </template>
            </tr>
            <tr v-if="!visible.length"><td :colspan="uaCols.colspan(1)" class="v-empty">Không có case khớp bộ lọc.</td></tr>
          </tbody>
        </table>
      </div>
      <BiPager v-model:page="page" v-model:size="size" :total="rows.length" label="case" />
    </section>
    <BiCaseDetail v-if="openRow" :id="openRow.id" :title="openRow.order || openRow.id.slice(0, 8)" :fields="[{ label: 'Publisher', value: openRow.sale_name || 'Chưa gán' }, { label: 'Dự án', value: openRow.project_name }, { label: 'Chiến dịch', value: openRow.campaign_code }, { label: 'Giá trị đơn', value: full(openRow.sale_amount) }, { label: 'Đối tác phải trả', value: full(openRow.partner_owed || 0) }]" @close="openRow = null" />
  </div>
</template>

<style scoped>
.ua-search { width: 240px; height: 32px; padding: 0 10px; border: 1px solid #8a8886; border-radius: 2px; }
</style>
