# RBAC

Tenant authorization is roles plus overrides. A user may have multiple roles. Scope on a granting role is SELF, TEAM, LINE, DEPARTMENT, TENANT, or ALL. The widest granting scope wins. An allow override with no role grant uses TENANT. A deny override removes the permission after allows. Deny wins.

The protected Tenant Admin role cannot be removed from the last member who holds a protected role.

Platform authorization is separate. Roles are owner, operator, support, and billing. They are not rows in the tenant permission table, and a tenant admin is not a platform owner.

Scope is returned by the API. It is not yet applied to affiliate rows because those rows do not exist. TEAM, LINE, and DEPARTMENT need an org tree before they filter data. That is intentionally unfinished.
