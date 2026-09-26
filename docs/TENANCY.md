# Tenancy

Every tenant-owned row in this phase has `tenant_id` except the global user and the platform tables.

The tenant is taken from the session membership. If the user has one active membership, that tenant is used. If the user has several, `X-Tenant-ID` is required and must match a membership. A platform role does not open the tenant plane.

Suspended tenants are not selectable. Disabled memberships are not selectable.

Creating a tenant also creates a protected Tenant Admin role with every catalog permission and assigns it to the owner.
