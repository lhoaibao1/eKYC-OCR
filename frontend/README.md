# Frontend

Nuxt 4 console for the tenant plane (`/app`) and the control plane (`/control`).

The browser calls `/api`, which Nitro proxies to the Go API on `127.0.0.1:3410`.
Session cookies stay on the Nuxt origin. The console is client-rendered so the
proxy and cookie share one host.

```
npm install
npm run dev
```
