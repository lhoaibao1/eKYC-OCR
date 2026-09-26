# Frontend architecture

Nuxt 4, Vue 3, TypeScript. `srcDir` is `.` so `pages/`, `components/`, and `layouts/` stay where this project requires them. Nuxt 4's default `app/` source root would have moved those directories.

The console is client-rendered. Nitro proxies `/api` to the Go process, so the session cookie is same-origin.

Pinia holds session and tenant context. TanStack Query loads control-plane lists. Zod and VeeValidate validate login and tenant creation. TanStack Table renders the tenant list. date-fns formats a license expiry. Lucide supplies the sign-out icon. UI primitives follow the shadcn-vue shape (cva, tailwind) without the interactive CLI, which would relocate folders.

Middleware:

- `guest` on login
- `platform` on `/control`
- `tenant` on `/app`, which redirects a locked module to the dashboard

The redirect is only a UX hint. The API still enforces the license.
