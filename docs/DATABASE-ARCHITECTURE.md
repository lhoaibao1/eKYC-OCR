# Database architecture

Development database: `3rdvn_affiliate_saas_dev`.
Test database: `3rdvn_affiliate_saas_test`.
Both are owned by role `affiliate_saas`. `affhub_demo` is not used.

Migrations are ordered SQL files in `migrations/`. The runner records versions in `schema_migrations`. sqlc reads those files as the schema, so a migration file contains only forward SQL.

Foundation tables: users, sessions, platform_users, tenants, tenant_users, permissions, roles, role_permissions, user_roles, user_permission_overrides, modules, module_dependencies, plans, plan_modules, plan_quotas, licenses, license_modules, subscriptions, api_licenses, api_license_audit, usage_counters, platform_audit_logs, audit_logs, domains, tenant_branding.

Uniqueness that matters now: user email, tenant slug, plan code, API client id, usage counter `(tenant, metric, window)`.

Affiliate uniqueness `(campaign, external order id)` is specified and not created yet.
