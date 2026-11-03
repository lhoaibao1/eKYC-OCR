// The build this server runs (owner, 2026-10-24: "buộc user phải update lên giao diện mới nhất"). A phone or tab
// running an older build sees the update screen (components/layout/UpdateGate.vue); what changed comes from
// GET /api/v1/app/release (the owner's notes for computers or for phones).
export default defineEventHandler((event) => {
  setHeader(event, "Cache-Control", "no-store, max-age=0")
  return { build: useRuntimeConfig().app.buildId }
})
