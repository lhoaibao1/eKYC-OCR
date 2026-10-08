# Product

3RDVN HUB is a self-hosted affiliate CRM. One customer instance owns its users, advertisers, projects, campaigns, tracking links, clicks, conversions, postbacks, leads, commissions, finance and settings.

3RDVN CONTROL is a separate plane in the same binary. It owns tenants, licenses, API licenses, instances, entitlements, releases, channels, artifacts and update policy. Customer operational rows stay in the tenant database. An API license is not a session cookie.

Business order:

Advertiser → project → campaign/offer → tracking link → click → postback → conversion/lead → commission snapshot → ledger/payment → reports.

UPL, TKTT and lost-order tickets are manual operations on leads and orders. They are not separate products.

Partner channel stays unpublished.

Current runtime:

- Source: `/opt/3rdvn-affiliate-saas`, branch `lifecycle/v1.0.1-real-vps`, commit `b8a1852` plus uncommitted work.
- UAT: `https://hub-accept.180.93.32.170.nip.io` (Nuxt `127.0.0.1:3620`, API `127.0.0.1:3610`).
- Production: `https://app.3rdvn.io.vn` (Nuxt `127.0.0.1:3420`, API `127.0.0.1:3410`).
- Legacy `/opt/3rdvn-hub-demo` is read-only reference. Do not modify it.
