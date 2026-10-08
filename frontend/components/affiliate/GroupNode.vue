<script setup lang="ts">
import { Pencil, Plus, Trash2 } from "lucide-vue-next"
import type { Component } from "vue"

// One group in the Kênh → Vùng → Team tree, with the groups inside it.
type Kind = "channel" | "region" | "team"
type Group = { id: string; code: string; name: string; kind: Kind; manager_id: string; parent_id: string; manager_name?: string; members: number }
const props = defineProps<{
  group: Group
  kinds: Record<Kind, { label: string; child: Kind | "" }>
  childrenOf: (g: Group) => Group[]
  iconOf: (k: Kind) => Component
  line: (g: Group) => string
  manage: boolean
}>()
const emit = defineEmits<{ add: [kind: Kind, parent: string]; edit: [g: Group]; remove: [g: Group] }>()
const child = computed(() => props.kinds[props.group.kind].child)
const kids = computed(() => props.childrenOf(props.group))
</script>
<template>
  <div class="gn" :class="`gn--${group.kind}`">
    <div class="gn-row">
      <span class="gn-icon"><component :is="iconOf(group.kind)" :size="17" /></span>
      <div class="gn-title">
        <strong>{{ kinds[group.kind].label }} {{ group.name }}</strong>
        <small><span class="gn-code">{{ group.code }}</span> · {{ line(group) }}</small>
      </div>
      <div v-if="manage" class="gn-tools">
        <button v-if="child" type="button" :title="`Thêm ${kinds[child].label.toLowerCase()}`" @click="emit('add', child, group.id)"><Plus :size="15" /></button>
        <button type="button" title="Sửa" @click="emit('edit', group)"><Pencil :size="15" /></button>
        <button type="button" class="gn-danger" title="Xóa" @click="emit('remove', group)"><Trash2 :size="15" /></button>
      </div>
    </div>
    <div v-if="child" class="gn-kids">
      <GroupNode v-for="k in kids" :key="k.id" :group="k" :kinds="kinds" :children-of="childrenOf" :icon-of="iconOf" :line="line" :manage="manage" @add="(a, b) => emit('add', a, b)" @edit="(g) => emit('edit', g)" @remove="(g) => emit('remove', g)" />
      <p v-if="!kids.length" class="gn-muted">Chưa có {{ kinds[child].label.toLowerCase() }} nào.</p>
    </div>
  </div>
</template>
<style scoped>
.gn { display: grid; gap: 6px; }
.gn-row { display: flex; align-items: center; gap: 12px; padding: 6px 8px; border-radius: 12px; }
.gn--team .gn-row { border: 1px solid var(--hub-line, var(--color-border-default)); }
.gn-icon { flex: none; display: grid; place-items: center; width: 32px; height: 32px; border-radius: 10px; color: var(--hub-accent, var(--color-brand)); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); }
.gn--region .gn-icon { color: #0284c7; background: rgba(2, 132, 199, .1); }
.gn--team .gn-icon { color: #0d9488; background: rgba(13, 148, 136, .1); }
.gn-title { display: grid; gap: 1px; min-width: 0; flex: 1; }
.gn-title small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .8rem; }
.gn-code { font-family: ui-monospace, monospace; font-weight: 600; }
.gn-tools { display: flex; gap: 4px; }
.gn-tools button { display: grid; place-items: center; width: 30px; height: 30px; border: 0; border-radius: 8px; background: transparent; color: var(--hub-muted, var(--color-body-subtle)); cursor: pointer; }
.gn-tools button:hover { background: color-mix(in srgb, currentColor 10%, transparent); color: inherit; }
.gn-tools .gn-danger:hover { background: rgba(220, 38, 38, .1); color: #dc2626; }
.gn-kids { display: grid; gap: 6px; padding-left: 20px; margin-left: 16px; border-left: 2px solid color-mix(in srgb, var(--hub-accent, #6d4aff) 18%, transparent); }
.gn-muted { margin: 0; padding: 4px 8px; color: var(--hub-muted, var(--color-body-subtle)); font-size: .84rem; }
</style>
