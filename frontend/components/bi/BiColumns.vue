<script setup lang="ts">
import { Columns3, GripVertical, Lock } from "lucide-vue-next"
import BiDialog from "./BiDialog.vue"
import type { MyColumns } from "~/composables/useMyColumns"

// "Cột" button + "Cột hiển thị" dialog for every table of the Đối soát app (owner, 2026-11-07: "làm tất cả các
// modules"). The choice is the person's own (useMyColumns saves it per user + unit on the server).
//
// Usage — one table:
//   const vatCols = useMyColumns("ds.taxes.vat", [{ key: "partner", label: "Đối tác", required: true }, …])
//   <header class="v-h"><h4>…</h4><BiColumns :cols="vatCols" /></header>
//   (inside <span class="v-tools"> when the header has one)
//
// Parent table + its child table in ONE dialog (two groups, one "Áp dụng"):
//   <BiColumns :groups="[{ title: 'Bảng người', cols: peopleCols }, { title: 'Chiến dịch của người', cols: itemCols }]" />
//
// Opening it from elsewhere: `vatCols.open = true` (the first group's `open` drives the dialog).
// Columns not in the chooser (checkbox, action buttons) stay as plain <th>/<td> in the table.
type Group = { title?: string; cols: MyColumns }
const props = defineProps<{ cols?: MyColumns; groups?: Group[]; label?: string }>()

const list = computed<Group[]>(() => props.groups?.length ? props.groups : props.cols ? [{ cols: props.cols }] : [])
const isOpen = computed({
  get: () => !!list.value[0]?.cols.open,
  set: (v: boolean) => { const c = list.value[0]?.cols; if (c) c.open = v },
})

type Item = { key: string; label: string; on: boolean; required: boolean }
const items = ref<Item[][]>([])
function load(defaults = false) {
  items.value = list.value.map((g) => (defaults ? g.cols.defaults : g.cols.choice).map((c) => ({ key: c.key, label: c.label, on: c.on, required: !!c.required })))
}
watch(isOpen, (v) => v && load(), { immediate: true })

// Drag to reorder (same handling as components/data/ColumnChooser.vue), Alt+↑/↓ from the keyboard.
const drag = ref<{ g: number; i: number } | null>(null)
const over = ref<{ g: number; i: number } | null>(null)
function dragStart(g: number, i: number, e: DragEvent) {
  drag.value = { g, i }
  e.dataTransfer?.setData("text/plain", String(i))
  if (e.dataTransfer) e.dataTransfer.effectAllowed = "move"
}
function dragEnter(g: number, i: number) {
  if (drag.value?.g === g) over.value = { g, i }
}
function move(g: number, from: number, to: number) {
  const rows = items.value[g]
  if (!rows || from === to || to < 0 || to >= rows.length) return
  const next = [...rows]
  const [m] = next.splice(from, 1)
  next.splice(to, 0, m!)
  items.value.splice(g, 1, next)
}
function drop(g: number, i: number) {
  const d = drag.value
  drag.value = over.value = null
  if (d && d.g === g) move(g, d.i, i)
}
function onKey(g: number, i: number, e: KeyboardEvent) {
  if (!e.altKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return
  e.preventDefault()
  const to = i + (e.key === "ArrowUp" ? -1 : 1)
  move(g, i, to)
  nextTick(() => (document.querySelector(`[data-bi-cols="${g}-${to}"]`) as HTMLElement | null)?.focus())
}
function toggle(g: number, i: number, e?: Event) {
  const it = items.value[g]?.[i]
  // The last shown column cannot be turned off: put the box back in step when the change is refused.
  if (it && !it.required && !(it.on && items.value[g]!.filter((x) => x.on).length === 1)) it.on = !it.on
  const box = e?.target as HTMLInputElement | null
  if (box && it) box.checked = it.on
}

function apply() {
  list.value.forEach((grp, g) => {
    const rows = items.value[g] ?? []
    void grp.cols.save(rows.map((r) => r.key), rows.filter((r) => !r.on).map((r) => r.key))
  })
  isOpen.value = false
}
function backToDefault() {
  list.value.forEach((grp) => void grp.cols.reset())
  load(true)
  isOpen.value = false
}
const at = (a: { g: number; i: number } | null, g: number, i: number) => a?.g === g && a.i === i
</script>

<template>
  <button v-if="list.length" type="button" class="bi-cols__btn" :title="label || 'Chọn cột hiển thị'" @click="isOpen = true"><Columns3 :size="14" /> Cột</button>
  <BiDialog v-if="isOpen" title="Cột hiển thị" sub="Bật, tắt cột; kéo thả hoặc Alt + ↑/↓ để đổi thứ tự. Chỉ áp dụng cho tài khoản của bạn." @close="isOpen = false">
    <div class="bi-cols">
      <section v-for="(grp, g) in list" :key="g" class="bi-cols__group">
        <h5 v-if="grp.title">{{ grp.title }}</h5>
        <ol class="bi-cols__list">
          <li
            v-for="(it, i) in items[g]"
            :key="it.key"
            :data-bi-cols="`${g}-${i}`"
            tabindex="0"
            draggable="true"
            :class="{ 'is-off': !it.on, 'is-drag': at(drag, g, i), 'is-over': at(over, g, i) && !at(drag, g, i) }"
            :aria-label="`${it.label}${it.required ? ', bắt buộc' : ''}. Alt + mũi tên lên xuống để đổi thứ tự`"
            @dragstart="dragStart(g, i, $event)"
            @dragenter.prevent="dragEnter(g, i)"
            @dragover.prevent
            @drop.prevent="drop(g, i)"
            @dragend="drag = over = null"
            @keydown="onKey(g, i, $event)"
          >
            <span class="bi-cols__grip" title="Kéo để đổi thứ tự"><GripVertical :size="14" /></span>
            <label><input type="checkbox" :checked="it.on" :disabled="it.required" @change="toggle(g, i, $event)" /> {{ it.label }}</label>
            <small v-if="it.required" class="bi-cols__req"><Lock :size="11" /> Bắt buộc</small>
          </li>
        </ol>
      </section>
    </div>
    <template #actions>
      <button type="button" class="bi-cols__ghost bi-cols__left" @click="backToDefault">Mặc định</button>
      <button type="button" class="bi-cols__ghost" @click="isOpen = false">Huỷ</button>
      <button type="button" class="bi-cols__primary" @click="apply">Áp dụng</button>
    </template>
  </BiDialog>
</template>

<style scoped>
/* Prefix .bi-cols (pages/bi.vue already uses .v-cols for the column chart). Power BI look: square, Segoe UI. */
.bi-cols__btn { display: inline-flex; align-items: center; gap: 4px; height: 24px; padding: 0 8px; border: 0; border-radius: 2px; background: transparent; color: #605E5C; font: 12px "Segoe UI", -apple-system, Arial, sans-serif; cursor: pointer; white-space: nowrap; }
.bi-cols__btn:hover { background: #F3F2F1; color: #252423; }
.bi-cols { display: grid; gap: 14px; font-family: "Segoe UI", -apple-system, Arial, sans-serif; font-size: 13px; color: #252423; }
.bi-cols__group h5 { margin: 0 0 6px; font-size: 13px; font-weight: 600; color: #252423 !important; }
.bi-cols__list { display: grid; gap: 2px; margin: 0; padding: 0; list-style: none; max-height: 52vh; overflow: auto; }
.bi-cols__list li { display: flex; align-items: center; gap: 8px; min-height: 32px; padding: 0 8px; border: 1px solid transparent; border-radius: 0; user-select: none; cursor: grab; outline: none; }
.bi-cols__list li:hover { background: #F3F2F1; }
.bi-cols__list li:focus-visible { border-color: #118DFF; }
.bi-cols__list label { display: flex; flex: 1; align-items: center; gap: 8px; cursor: pointer; }
.bi-cols__list input { width: 14px; height: 14px; margin: 0; accent-color: #118DFF; }
.bi-cols__list .is-off label { color: #605E5C; }
.bi-cols__list .is-drag { opacity: .4; }
.bi-cols__list .is-over { border-color: #118DFF; background: #EFF6FC; }
.bi-cols__grip { display: inline-grid; place-items: center; color: #A19F9D; }
.bi-cols__req { display: inline-flex; align-items: center; gap: 3px; font-size: 11px; color: #605E5C; }
.bi-cols__ghost, .bi-cols__primary { height: 32px; padding: 0 16px; border-radius: 2px; font: 600 13px "Segoe UI", -apple-system, Arial, sans-serif; cursor: pointer; }
.bi-cols__ghost { border: 1px solid #8A8886; background: #fff; color: #252423; }
.bi-cols__ghost:hover { background: #F3F2F1; }
.bi-cols__primary { border: 0; background: #118DFF; color: #fff !important; }
.bi-cols__primary:hover { background: #0F7FE6; }
.bi-cols__left { margin-right: auto; }
</style>
