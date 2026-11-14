// Short tracking links (https://<link domain>/t/<code>) — the API records the click and redirects.
// The API is picked when the server starts, not at build time: promote-uat copies the UAT build to Prod as it is, and
// a fixed :3410 sent UAT link clicks to the Prod API ("tracking link not found"; owner, 2026-11-06).
const api = process.env.HUB_API || (process.env.PORT === "3421" ? "http://127.0.0.1:3411" : "http://127.0.0.1:3410")

export default defineEventHandler((event) => {
  const rest = event.path.replace(/^\/t\//, "")
  // The API answers 302 to the partner; the browser must get that redirect, not the partner's page fetched here.
  // h3 drops Accept when proxying; the API needs it to answer a dead link with a page instead of JSON (2026-11-12).
  return proxyRequest(event, `${api}/api/v1/track/${rest}`, { fetchOptions: { redirect: "manual" }, headers: { accept: getRequestHeader(event, "accept") || "" } })
})
