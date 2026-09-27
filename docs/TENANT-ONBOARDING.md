# Tenant onboarding

The control plane creates a tenant in one transaction:

1. Tenant row (server-generated id, slug from the form).
2. Tenant admin user and membership.
3. Plan (must already exist).
4. License and subscription for that plan.
5. Brand name stored on `tenant_branding`.

After that, still in the control plane and still scoped to the tenant id returned by create:

6. Branding — logo, favicon, primary, secondary (`#rrggbb` or empty), email-from. Email-from is stored and is not sent.
7. Domain — inserted as `pending`. The tenant can request a hostname when `custom_domain` is licensed. Only the control plane can mark it verified, active, or disabled.
8. Ready — the admin signs in. If the tenant is `suspended`, tenant APIs refuse the session.

No tenant id is hardcoded in the UI. North and South DEVELOPMENT tenants in the dev database are fixtures, not a template for new customers.

White-label edits require `settings.manage` and the `white_label` module. Reading branding does not. Login branding is returned from `GET /api/v1/meta` only when the request host matches a domain in status `active`. Loopback does not match a customer hostname, so the staging login page stays unbranded.
