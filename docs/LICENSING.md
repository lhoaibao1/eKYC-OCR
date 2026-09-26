# Licensing

A tenant has a history of licenses. Creating a license cancels previous TRIAL or ACTIVE rows and writes a subscription row for the same period. The newest license is current.

Effective access:

- status must be TRIAL or ACTIVE
- start time must be in the past
- expiry, if set, must be in the future
- SUSPENDED, EXPIRED, and CANCELLED enable nothing
- plan modules turn on
- license_modules overrides force on or off
- a module with a missing dependency is turned off

The frontend may hide a locked module. `GET /api/v1/tenant/modules/{module}` still returns 403 `license_blocked`.
