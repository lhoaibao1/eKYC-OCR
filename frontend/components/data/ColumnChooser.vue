<script setup lang="ts">
import { GripVertical, RotateCcw, Save } from "lucide-vue-next"

// Pick the columns of one table and their order. Saved for the whole unit by the caller — or, with `personal`
// (owner, 2026-11-07: "làm tất cả các modules"), only for the signed-in person: then it emits `apply` with the
// full order and the hidden keys (useMyColumns.save) and "Mặc định" emits `reset` (useMyColumns.reset).
// A `required` column is always on (checkbox locked).
type Item = { key: string; label: string; on: boolean; required?: boolean }
const props = defineProps<{ columns: { key: string; label: string; required?: boolean }[]; chosen: string[]; defaults: string[]; saving?: boolean; personal?: boolean }>()
const emit = defineEmits<{ save: [keys: string[]]; apply: [choice: { order: string[]; hidden: string[] }]; reset: [] }>()
const open = defineModel<boolean>("open", { default: false })
// Whose view is being edited (owner, 2026-10-03: managers and members see different columns). Shown only to admins.
const audience = defineModel<"admin" | "member" | "">("audience", { default: "" })
const items = ref<Item[]>([])
function load(chosen: string[]) {
  const on = chosen.filter((k) => props.columns.some((c) => c.key === k))
  const base = on.length ? on : props.columns.map((c) => c.key)
  // Required columns are always on, even if a saved choice missed them.
  const list = [...base, ...props.columns.filter((c) => c.required && !base.includes(c.key)).map((c) => c.key)]
  const col = (k: string) => props.columns.find((c) => c.key === k)!
  items.value = [
    ...list.map((k) => ({ key: k, label: col(k).label, on: true, required: col(k).required })),
    ...props.columns.filter((c) => !list.includes(c.key)).map((c) => ({ key: c.key, label: c.label, on: false, required: c.required })),
  ]
}
watch(open, (v) => v && load(props.chosen), { immediate: true })
watch(() => props.chosen, (c) => { if (open.value) load(c) })
const shown = computed(() => items.value.filter((i) => i.on))
// Drag a shown column onto another shown one to reorder (owner, 2026-10-02: drag, not up/down clicks).
const dragFrom = ref<number | null>(null)
const dragOver = ref<number | null>(null)
function dragStart(i: number, e: DragEvent) {
  dragFrom.value = i
  e.dataTransfer?.setData("text/plain", String(i))
  if (e.dataTransfer) e.dataTransfer.effectAllowed = "move"
}
function dragEnter(i: number) {
  if (dragFrom.value === null || !items.value[i]?.on) return
  dragOver.value = i
}
function drop(i: number) {
  const from = dragFrom.value
  dragFrom.value = dragOver.value = null
  if (from === null || from === i || !items.value[i]?.on) return
  const list = [...items.value]
  const [moved] = list.splice(from, 1)
  list.splice(i, 0, moved!)
  items.value = list
}
function toggle(i: number) {
  const item = items.value[i]!
  if (item.on && (item.required || shown.value.length === 1)) return
  const list = items.value.filter((_, x) => x !== i)
  list.splice(list.filter((x) => x.on).length, 0, { ...item, on: !item.on })
  items.value = list
}
function save() {
  if (!props.personal) return emit("save", shown.value.map((i) => i.key))
  emit("apply", { order: items.value.map((i) => i.key), hidden: items.value.filter((i) => !i.on).map((i) => i.key) })
  open.value = false
}
function defaultsClick() {
  if (!props.personal) return load(props.defaults)
  emit("reset")
  open.value = false
}
const description = computed(() => props.personal
  ? "Bật, tắt cột; kéo thả để đổi thứ tự. Chỉ áp dụng cho tài khoản của bạn."
  : audience.value
    ? "Bật, tắt cột; kéo thả để đổi thứ tự. Chọn riêng cho quản trị và cho thành viên."
    : "Bật, tắt cột; kéo thả để đổi thứ tự. Áp dụng cho mọi người trong đơn vị.")
</script>
<template>
  <FormDialog v-model:open="open" title="Cột hiển thị" :description="description" size="lg">
    <div class="cc">
      <div v-if="audience && !personal" class="cc-who" role="tablist">
        <button type="button" role="tab" :aria-selected="audience === 'admin'" @click="audience = 'admin'">Quản trị thấy</button>
        <button type="button" role="tab" :aria-selected="audience === 'member'" @click="audience = 'member'">Thành viên thấy</button>
      </div>
      <p v-if="audience === 'member' && !personal" class="cc-note">Thành viên (Publisher, TeamLead, AM…) chỉ thấy các cột bật ở đây. Chưa lưu thì họ thấy giống quản trị.</p>
      <div class="cc-preview"><span v-for="i in shown" :key="i.key">{{ i.label }}</span></div>
      <ol class="cc-list">
        <li
          v-for="(item, i) in items"
          :key="item.key"
          :class="{ 'cc-off': !item.on, 'cc-drag': dragFrom === i, 'cc-over': dragOver === i && dragFrom !== i }"
          :draggable="item.on"
          @dragstart="dragStart(i, $event)"
          @dragenter.prevent="dragEnter(i)"
          @dragover.prevent
          @drop.prevent="drop(i)"
          @dragend="dragFrom = dragOver = null"
        >
          <span v-if="item.on" class="cc-grip" title="Kéo để đổi thứ tự"><GripVertical :size="15" /></span>
          <label :title="item.required ? 'Cột bắt buộc' : undefined"><input type="checkbox" :checked="item.on" :disabled="item.required" @change="toggle(i)" /> {{ item.label }}</label>
          <span v-if="item.required" class="cc-req">Bắt buộc</span>
        </li>
      </ol>
      <div class="cc-actions">
        <Button type="button" :disabled="saving" @click="save"><Save :size="15" /> {{ personal ? "Áp dụng" : "Lưu" }}</Button>
        <Button type="button" variant="ghost" @click="defaultsClick"><RotateCcw :size="15" /> Mặc định</Button>
      </div>
    </div>
  </FormDialog>
</template>
<style scoped>
.cc { display: grid; gap: 12px; }
.cc-who { display: inline-flex; justify-self: start; gap: 4px; padding: 4px; border-radius: 999px; background: color-mix(in srgb, currentColor 6%, transparent); }
.cc-who button { padding: 7px 16px; border: 0; border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .88rem; cursor: pointer; }
.cc-who button[aria-selected="true"] { background: var(--hub-accent, #6d4aff); color: #fff !important; font-weight: 600; }
.cc-note { margin: 0; font-size: .84rem; color: var(--hub-muted, var(--color-body-subtle)); }
.cc-preview { display: flex; flex-wrap: wrap; gap: 6px; }
.cc-preview span { padding: 3px 10px; border-radius: 999px; font-size: .8rem; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, var(--color-brand)); }
.cc-list { display: grid; grid-template-columns: repeat(auto-fill, minmax(230px, 1fr)); gap: 6px; margin: 0; padding: 0; list-style: none; max-height: 52vh; overflow: auto; }
.cc-list li { display: flex; align-items: center; justify-content: flex-start; gap: 8px; user-select: none; padding: 7px 10px; border-radius: 10px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.cc-list label { display: flex; align-items: center; gap: 8px; cursor: pointer; font-size: .9rem; }
.cc-off { opacity: .6; }
.cc-list li[draggable="true"] { cursor: grab; }
.cc-grip { display: inline-grid; place-items: center; color: var(--hub-muted, #9ca3af); }
.cc-drag { opacity: .4; }
.cc-over { border-color: var(--hub-accent, #6d4aff) !important; box-shadow: 0 0 0 2px color-mix(in srgb, var(--hub-accent, #6d4aff) 25%, transparent); }
.cc-move { display: flex; gap: 2px; }
.cc-move button { display: grid; place-items: center; width: 26px; height: 26px; border: 0; border-radius: 7px; background: transparent; color: inherit; cursor: pointer; }
.cc-move button:hover:not(:disabled) { background: color-mix(in srgb, currentColor 10%, transparent); }
.cc-move button:disabled { opacity: .3; cursor: default; }
.cc-actions { display: flex; gap: 8px; }
.cc-req { margin-left: auto; font-size: .75rem; color: var(--hub-muted, #9ca3af); }
</style>
