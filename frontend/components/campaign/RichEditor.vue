<script setup lang="ts">
// Rich-text editor for campaign content (owner, 2026-09-30): headings, bold/italic/underline, lists, alignment,
// links, uploaded images, tables (ô) and framed boxes (khung). The HTML it produces is cleaned again on the server.
import { EditorContent, useEditor } from "@tiptap/vue-3"
import { normalizeImage } from "~/lib/image/normalize"
import StarterKit from "@tiptap/starter-kit"
import Image from "@tiptap/extension-image"
import TextAlign from "@tiptap/extension-text-align"
import { TableKit } from "@tiptap/extension-table"
import {
  AlignCenter, AlignJustify, AlignLeft, AlignRight, Bold, Columns3, Heading2, Heading3, ImagePlus, Italic, Link2, List,
  ListOrdered, Minus, Redo2, Rows3, SquareDashed, Table2, Trash2, Underline, Undo2, Unlink,
} from "lucide-vue-next"
import { toast } from "~/stores/toast"
import { plainToHtml } from "~/lib/richText"

const props = defineProps<{ modelValue: string; uploadUrl: string }>()
const emit = defineEmits<{ "update:modelValue": [value: string] }>()

const editor = useEditor({
  content: plainToHtml(props.modelValue),
  extensions: [
    StarterKit.configure({ heading: { levels: [2, 3] }, link: { openOnClick: false, autolink: true, HTMLAttributes: { target: "_blank", rel: "noopener noreferrer nofollow" } } }),
    Image.configure({ inline: false }),
    TextAlign.configure({ types: ["heading", "paragraph", "tableCell", "tableHeader"] }),
    TableKit.configure({ table: { resizable: false } }),
  ],
  onUpdate: ({ editor }) => emit("update:modelValue", editor.isEmpty ? "" : editor.getHTML()),
})
watch(() => props.modelValue, (v) => {
  const e = editor.value
  if (e && v !== e.getHTML() && !(v === "" && e.isEmpty)) e.commands.setContent(plainToHtml(v), { emitUpdate: false })
})
onBeforeUnmount(() => editor.value?.destroy())

const on = (name: string, attrs?: Record<string, unknown>) => editor.value?.isActive(name, attrs) ?? false
const aligned = (value: string) => editor.value?.isActive({ textAlign: value }) ?? false
const chain = () => editor.value!.chain().focus()

async function setLink() {
  const prev = String(editor.value?.getAttributes("link").href ?? "")
  const url = await askText({ kind: "info", title: "Gắn liên kết", body: "Để trống để bỏ liên kết.", ok: "Gắn", input: { label: "Đường dẫn (https://… hoặc /campaigns/…)", value: prev || "https://" } })
  if (url === null) return
  const clean = url.trim()
  if (!clean || clean === "https://") {
    chain().extendMarkRange("link").unsetLink().run()
    return
  }
  chain().extendMarkRange("link").setLink({ href: clean }).run()
}

const fileInput = ref<HTMLInputElement | null>(null)
const uploading = ref(false)
async function upload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ""
  if (!file) return
  uploading.value = true
  try {
    const body = new FormData()
    body.set("file", await normalizeImage(file))
    const res = await fetch(props.uploadUrl, { method: "POST", credentials: "include", body })
    const payload = await res.json().catch(() => ({}))
    if (!res.ok) throw new Error(payload?.error?.message || "Không tải được ảnh")
    chain().setImage({ src: payload.data.url, alt: file.name.replace(/\.[^.]+$/, "") }).run()
  } catch (err) {
    toast({ tone: "error", title: err instanceof Error ? err.message : "Không tải được ảnh" })
  } finally {
    uploading.value = false
  }
}
</script>
<template>
  <div class="rte">
    <div v-if="editor" class="rte__bar" role="toolbar" aria-label="Định dạng">
      <button type="button" title="Hoàn tác" @click="chain().undo().run()"><Undo2 :size="16" /></button>
      <button type="button" title="Làm lại" @click="chain().redo().run()"><Redo2 :size="16" /></button>
      <span class="rte__sep" />
      <button type="button" title="Tiêu đề lớn" :class="{ on: on('heading', { level: 2 }) }" @click="chain().toggleHeading({ level: 2 }).run()"><Heading2 :size="16" /></button>
      <button type="button" title="Tiêu đề nhỏ" :class="{ on: on('heading', { level: 3 }) }" @click="chain().toggleHeading({ level: 3 }).run()"><Heading3 :size="16" /></button>
      <button type="button" title="Đậm" :class="{ on: on('bold') }" @click="chain().toggleBold().run()"><Bold :size="16" /></button>
      <button type="button" title="Nghiêng" :class="{ on: on('italic') }" @click="chain().toggleItalic().run()"><Italic :size="16" /></button>
      <button type="button" title="Gạch chân" :class="{ on: on('underline') }" @click="chain().toggleUnderline().run()"><Underline :size="16" /></button>
      <span class="rte__sep" />
      <button type="button" title="Canh trái" :class="{ on: aligned('left') }" @click="chain().setTextAlign('left').run()"><AlignLeft :size="16" /></button>
      <button type="button" title="Canh giữa" :class="{ on: aligned('center') }" @click="chain().setTextAlign('center').run()"><AlignCenter :size="16" /></button>
      <button type="button" title="Canh phải" :class="{ on: aligned('right') }" @click="chain().setTextAlign('right').run()"><AlignRight :size="16" /></button>
      <button type="button" title="Canh đều" :class="{ on: aligned('justify') }" @click="chain().setTextAlign('justify').run()"><AlignJustify :size="16" /></button>
      <span class="rte__sep" />
      <button type="button" title="Danh sách chấm" :class="{ on: on('bulletList') }" @click="chain().toggleBulletList().run()"><List :size="16" /></button>
      <button type="button" title="Danh sách số" :class="{ on: on('orderedList') }" @click="chain().toggleOrderedList().run()"><ListOrdered :size="16" /></button>
      <button type="button" title="Khung nổi bật" :class="{ on: on('blockquote') }" @click="chain().toggleBlockquote().run()"><SquareDashed :size="16" /></button>
      <button type="button" title="Đường kẻ ngang" @click="chain().setHorizontalRule().run()"><Minus :size="16" /></button>
      <span class="rte__sep" />
      <button type="button" title="Chèn link" :class="{ on: on('link') }" @click="setLink"><Link2 :size="16" /></button>
      <button v-if="on('link')" type="button" title="Bỏ link" @click="chain().unsetLink().run()"><Unlink :size="16" /></button>
      <button type="button" title="Chèn ảnh" :disabled="uploading" @click="fileInput?.click()"><ImagePlus :size="16" /></button>
      <input ref="fileInput" type="file" accept="image/*,.heic,.heif" hidden @change="upload" />
      <button type="button" title="Chèn bảng (ô)" @click="chain().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run()"><Table2 :size="16" /></button>
      <template v-if="on('table')">
        <button type="button" title="Thêm cột" @click="chain().addColumnAfter().run()"><Columns3 :size="16" /></button>
        <button type="button" title="Thêm dòng" @click="chain().addRowAfter().run()"><Rows3 :size="16" /></button>
        <button type="button" title="Xóa cột" @click="chain().deleteColumn().run()">− cột</button>
        <button type="button" title="Xóa dòng" @click="chain().deleteRow().run()">− dòng</button>
        <button type="button" title="Xóa bảng" @click="chain().deleteTable().run()"><Trash2 :size="16" /></button>
      </template>
    </div>
    <EditorContent :editor="editor" class="rte__body rich" />
  </div>
</template>
<style scoped>
.rte { border: 1px solid var(--color-border-default); border-radius: 12px; overflow: hidden; background: var(--color-neutral-primary, #fff); }
.rte__bar { position: sticky; top: 0; z-index: 1; display: flex; flex-wrap: wrap; gap: 2px; padding: 6px; border-bottom: 1px solid var(--color-border-default); background: var(--color-neutral-secondary-soft, #f7f7fb); }
.rte__bar button { display: inline-grid; place-items: center; min-width: 30px; height: 30px; padding: 0 6px; border: 0; border-radius: 7px; background: transparent; color: inherit; cursor: pointer; font: inherit; font-size: 12px; }
.rte__bar button:hover { background: color-mix(in srgb, currentColor 8%, transparent); }
.rte__bar button.on { background: var(--hub-accent, #6d4aff); color: #fff; }
.rte__bar button:disabled { opacity: .5; cursor: default; }
.rte__sep { width: 1px; margin: 4px 3px; background: var(--color-border-default); }
.rte__body :deep(.ProseMirror) { min-height: 140px; max-height: 420px; overflow: auto; padding: 12px 14px; outline: none; }
.rte__body :deep(.selectedCell) { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); }
</style>
