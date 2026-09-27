import { defineStore } from "pinia"

const key = "saas.sidebar.collapsed"

export const useUiStore = defineStore("ui", {
  state: () => ({
    sidebarCollapsed: false,
    hydrated: false,
  }),
  actions: {
    hydrate() {
      if (!import.meta.client || this.hydrated) return
      this.sidebarCollapsed = localStorage.getItem(key) === "1"
      this.hydrated = true
    },
    toggleSidebar() {
      this.sidebarCollapsed = !this.sidebarCollapsed
      localStorage.setItem(key, this.sidebarCollapsed ? "1" : "0")
    },
  },
})
