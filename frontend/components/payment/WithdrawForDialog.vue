<script setup lang="ts">
// Rút tiền hộ (owner, 2026-11-30: "Thêm cái nút admin tự bấm rút tiền hộ user như bữa t bảo"): the person who manages
// payments makes a member's withdrawal request for them — the member's own rules (định danh, ngân hàng, hợp đồng,
// số dư, mức tối thiểu) and Thuế TNCN are applied by the server (backend/server/withdraw_for_http.go); the request
// then waits on Duyệt rút tiền like any other.
import { api, ApiError } from "~/lib/api/client"
import { formatMinor } from "~/lib/format/money"
import { toast } from "~/stores/toast"

type Preview = {
  publisher_id: string
  name: string
  available: number
  held: number
  next_release: string | null
  bank: { bank_name: string; bank_account_number: string; bank_account_name: string; ready: boolean; kyc_done: boolean }
  contract_held: boolean
  min_amount: number
  blocked: string
}

const open = defineModel<boolean>("open", { default: false })
const props = defineProps<{ publisherId: string; name?: string }>()
const emit = defineEmits<{ done: [] }>()

const view = ref<Preview | null>(null)
const failed = ref("")
const amount = ref("")
const busy = ref(false)
const digits = (v: string) => Number(v.replace(/\D/g, "")) || 0
const typed = computed(() => digits(amount.value))
const tooMuch = computed(() => Boolean(view.value && typed.value > view.value.available))
const tooLittle = computed(() => Boolean(view.value && view.value.min_amount > 0 && typed.value > 0 && typed.value < view.value.min_amount))
const canSend = computed(() => Boolean(view.value && !view.value.blocked && typed.value > 0 && !tooMuch.value && !tooLittle.value && !busy.value))

watch(open, async (isOpen) => {
  if (!isOpen) return
  view.value = null
  failed.value = ""
  amount.value = ""
  try {
    const res = await api<{ data: Preview }>(`/api/v1/withdrawals/for/${props.publisherId}`)
    view.value = res.data
    amount.value = res.data.available > 0 ? res.data.available.toLocaleString("vi-VN") : ""
  } catch (err) {
    failed.value = err instanceof Error ? err.message : "Không đọc được số dư của thành viên"
  }
}, { immediate: true })

function onAmount(e: Event) {
  const n = digits((e.target as HTMLInputElement).value)
  amount.value = n ? n.toLocaleString("vi-VN") : ""
}

async function send() {
  if (!view.value || !canSend.value) return
  const who = view.value.name || props.name || "thành viên"
  if (!(await askConfirm({ kind: "money", title: `Tạo lệnh rút ${formatMinor(typed.value)} cho ${who}?`, body: "Lệnh rút sẽ chờ ở Duyệt rút tiền như khi thành viên tự rút; Thuế TNCN được trừ theo kỳ.", ok: "Tạo lệnh rút", cancel: "Thôi" }))) return
  busy.value = true
  try {
    const res = await api<{ data: { amount: number; tax: number; net: number; bank: string } }>(`/api/v1/withdrawals/for/${props.publisherId}`, { method: "POST", body: { amount: typed.value } })
    const d = res.data
    toast({ tone: "success", title: `Đã tạo lệnh rút ${formatMinor(d.amount)} cho ${who}`, description: `${d.tax ? `Thuế TNCN ${formatMinor(d.tax)} · ` : ""}thực nhận ${formatMinor(d.net)} · ${d.bank}. Lệnh đang chờ ở Duyệt rút tiền.` })
    open.value = false
    emit("done")
  } catch (err) {
    toast({ tone: "error", title: "Chưa tạo được lệnh rút", description: err instanceof ApiError || err instanceof Error ? err.message : "" })
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <FormDialog v-model:open="open" :title="`Rút tiền hộ${view?.name || name ? ` · ${view?.name || name}` : ''}`" description="Tạo lệnh rút thay thành viên, theo đúng quy định rút tiền của thành viên.">
    <div class="pwf">
      <p v-if="failed" class="pwf__warn" role="alert">{{ failed }}</p>
      <template v-else-if="view">
        <dl class="pwf__facts">
          <div><dt>Được rút</dt><dd class="pwf__money">{{ formatMinor(view.available) }}</dd></div>
          <div v-if="view.held"><dt>Tạm tính</dt><dd>{{ formatMinor(view.held) }}<span v-if="view.next_release"> · rút được từ {{ view.next_release }}</span></dd></div>
          <div><dt>Ngân hàng</dt><dd>{{ view.bank.ready ? `${view.bank.bank_name} · ${view.bank.bank_account_number} · ${view.bank.bank_account_name}` : "Chưa nhập đủ" }}</dd></div>
          <div><dt>Định danh</dt><dd>{{ view.bank.kyc_done ? "Đã xong" : "Chưa xong" }}</dd></div>
          <div v-if="view.contract_held"><dt>Hợp đồng</dt><dd>Chưa ký</dd></div>
          <div v-if="view.min_amount"><dt>Rút tối thiểu</dt><dd>{{ formatMinor(view.min_amount) }}</dd></div>
        </dl>
        <p v-if="view.blocked" class="pwf__warn" role="alert">{{ view.blocked }} — chưa tạo được lệnh rút.</p>
        <template v-else>
          <label class="pwf__field">
            <span>Số tiền rút (đ)</span>
            <span class="pwf__row">
              <input :value="amount" inputmode="numeric" autocomplete="off" aria-describedby="pwf-hint" @input="onAmount" @keydown.enter.prevent="send" />
              <Button type="button" variant="outline" @click="amount = view.available.toLocaleString('vi-VN')">Rút hết</Button>
            </span>
            <small id="pwf-hint" :class="{ 'pwf__err': tooMuch || tooLittle }">{{ tooMuch ? `Vượt số dư được rút (${formatMinor(view.available)})` : tooLittle ? `Thấp hơn mức tối thiểu ${formatMinor(view.min_amount)}` : "Thuế TNCN tự trừ theo kỳ khi tạo lệnh." }}</small>
          </label>
        </template>
      </template>
      <div class="pwf__actions">
        <Button type="button" variant="outline" @click="open = false">Đóng</Button>
        <Button v-if="view && !view.blocked" type="button" :disabled="!canSend" @click="send">Tạo lệnh rút</Button>
      </div>
    </div>
  </FormDialog>
</template>

<style scoped>
.pwf { display: grid; gap: 14px; font-size: 14px; color: inherit; }
.pwf__facts { display: grid; gap: 0; margin: 0; border: 1px solid var(--hub-line, #e0e0e0); border-radius: 10px; }
.pwf__facts > div { display: grid; grid-template-columns: 140px 1fr; gap: 12px; padding: 8px 12px; border-top: 1px solid var(--hub-line, #f0f0f0); }
.pwf__facts > div:first-child { border-top: 0; }
.pwf__facts dt { color: var(--hub-muted, #616161); }
.pwf__facts dd { margin: 0; overflow-wrap: anywhere; }
.pwf__money { font-weight: 600; }
.pwf__field { display: grid; gap: 6px; }
.pwf__field > span:first-child { font-weight: 600; }
.pwf__row { display: flex; gap: 8px; }
.pwf__row input { flex: 1; min-width: 0; height: 36px; padding: 0 10px; border: 1px solid var(--hub-line, #d1d1d1); border-radius: 10px; background: transparent; color: inherit; font: inherit; }
.pwf__field small { color: #616161; font-size: 12px; }
.pwf__field small.pwf__err { color: #b10e1c; }
.pwf__warn { margin: 0; padding: 8px 12px; border-left: 3px solid #b10e1c; background: #fdf3f4; color: #8a0b16; }
.pwf__actions { display: flex; justify-content: flex-end; gap: 8px; }
@media (max-width: 639px) { .pwf__facts > div { grid-template-columns: 1fr; gap: 2px; } }
</style>
