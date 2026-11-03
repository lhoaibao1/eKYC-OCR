export type User = { id: string; email: string; display_name: string; status: string; avatar_url?: string }
export type Membership = {
  tenant_user_id: string
  tenant_id: string
  slug: string
  name: string
  status: string
  tenant_status: string
}
export type Me = { user: User; platform_role: string; memberships: Membership[]; session?: { idle_minutes: number; max_hours: number }; ui_pref?: { ui_system: string; color_mode: string } }
export type ApiErrorBody = { error?: { code?: string; message?: string; request_id?: string } }
