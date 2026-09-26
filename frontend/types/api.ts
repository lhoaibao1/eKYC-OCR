export type User = { id: string; email: string; display_name: string; status: string }
export type Membership = {
  tenant_user_id: string
  tenant_id: string
  slug: string
  name: string
  status: string
  tenant_status: string
}
export type Me = { user: User; platform_role: string; memberships: Membership[] }
export type ApiErrorBody = { error?: { code?: string; message?: string; request_id?: string } }
