<script setup lang="ts">
const open = defineModel<boolean>("open", { default: false })
const props = withDefaults(defineProps<{ title: string; description?: string; dirty?: boolean; size?: "md" | "lg" }>(), { dirty: false, size: "md" })

async function onUpdate(next: boolean) {
  if (!next && props.dirty && !(await askConfirm({ kind: "warning", title: "Bỏ nội dung chưa lưu?", ok: "Bỏ nội dung", cancel: "Ở lại" }))) return
  open.value = next
}
</script>
<template>
  <Dialog :open="open" @update:open="onUpdate">
    <DialogTrigger><slot name="trigger" /></DialogTrigger>
    <DialogContent :title="title" :description="description" :size="size"><slot /></DialogContent>
  </Dialog>
</template>
