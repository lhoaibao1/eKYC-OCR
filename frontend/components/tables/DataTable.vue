<script setup lang="ts">
import { FlexRender, getCoreRowModel, useVueTable, type ColumnDef } from "@tanstack/vue-table"
const props = defineProps<{ rows: Record<string, unknown>[]; columns: ColumnDef<Record<string, unknown>, unknown>[] }>()
const table = useVueTable({
  get data() { return props.rows },
  get columns() { return props.columns },
  getCoreRowModel: getCoreRowModel(),
})
</script>
<template>
  <div class="overflow-hidden rounded-lg border border-line bg-panel">
    <table class="w-full text-left text-sm">
      <thead class="bg-paper">
        <tr v-for="group in table.getHeaderGroups()" :key="group.id">
          <th v-for="header in group.headers" :key="header.id" class="px-3 py-2 font-semibold">
            <FlexRender :render="header.column.columnDef.header" :props="header.getContext()" />
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in table.getRowModel().rows" :key="row.id" class="border-t border-line">
          <td v-for="cell in row.getVisibleCells()" :key="cell.id" class="px-3 py-2">
            <FlexRender :render="cell.column.columnDef.cell" :props="cell.getContext()" />
          </td>
        </tr>
        <tr v-if="rows.length === 0"><td class="px-3 py-4 text-ink/60" colspan="8">No rows.</td></tr>
      </tbody>
    </table>
  </div>
</template>
