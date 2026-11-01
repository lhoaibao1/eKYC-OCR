# Routes (doisoat.3rdvn.io.vn — Nuxt file routing, SPA)
| URL | File | Layout | Renders |
|---|---|---|---|
| /auth/reconcile | frontend/pages/auth/reconcile.vue | default (no shell) | Đối soát sign-in card: brand, email step → password step (SignInPane) → forgot (ForgotPane), Google/Microsoft buttons, scope note, support box, footer links |
| /bi | frontend/pages/bi.vue | bi | Power-BI style report: top bar, action bar with slicers, left page nav, report pages (cases, payments, receipts, statements, aging, payment orders, settings) |
| /unc | frontend/pages/unc.vue | bi | printable UNC (ủy nhiệm chi) |
| /privacy, /terms | frontend/pages/privacy.vue, terms.vue | default | legal pages |
Every other path on that host redirects to /bi (middleware/doisoat-host.global.ts); /auth/login → /auth/reconcile.
