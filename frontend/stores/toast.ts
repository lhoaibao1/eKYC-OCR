import { defineStore } from "pinia"

export type ToastTone = "success" | "error" | "warning" | "info"

export type ToastItem = {
  id: number
  tone: ToastTone
  title: string
  description?: string
}

let nextId = 1

export const useToastStore = defineStore("toast", {
  state: () => ({ items: [] as ToastItem[] }),
  actions: {
    push(input: { tone?: ToastTone; title: string; description?: string; corner?: boolean }) {
      // Every message is a plain line in the corner — no robot over the page (owner, 2026-10-08).
      const item: ToastItem = {
        id: nextId++,
        tone: input.tone ?? "info",
        title: input.title,
        description: input.description,
      }
      this.items.push(item)
      setTimeout(() => this.dismiss(item.id), 4200)
    },
    dismiss(id: number) {
      this.items = this.items.filter((item) => item.id !== id)
    },
  },
})

export function toast(input: { tone?: ToastTone; title: string; description?: string; corner?: boolean }) {
  useToastStore().push(input)
}
