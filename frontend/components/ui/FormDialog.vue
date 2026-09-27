<script setup lang="ts">
const open = defineModel<boolean>("open", { default: false })
const props = withDefaults(defineProps<{ title: string; description?: string; dirty?: boolean; size?: "md" | "lg" }>(), { dirty: false, size: "md" })

function onUpdate(next: boolean) {
  if (!next && props.dirty && !window.confirm("Bỏ nội dung chưa lưu?")) return
  open.value = next
}
</script>
<template>
  <Dialog :open="open" @update:open="onUpdate">
    <DialogTrigger><slot name="trigger" /></DialogTrigger>
    <DialogContent :title="title" :description="description" :size="size"><slot /></DialogContent>
  </Dialog>
</template>
