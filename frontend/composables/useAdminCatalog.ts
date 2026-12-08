/** Advertisers, projects and campaigns are kept on Admin (owner, 2026-12-08: "khi t thêm dự án vào admin thì nó tự
 * line qua rồi đó, có thể tắt bên HUB được rồi"; backend/server/admin_catalog.go): with release item admin_catalog on,
 * HUB shows them read-only — Admin pushes every change here within seconds, and HUB refuses edits. */
export function useAdminCatalog() {
  const { feature } = useFeatures()
  return { locked: computed(() => feature("admin_catalog")) }
}
