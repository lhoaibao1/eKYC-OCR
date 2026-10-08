import { movedPath } from "~/lib/routeMoves"

// Old addresses inside the app (links not yet updated, saved banners, notifications) go to their new place.
export default defineNuxtRouteMiddleware((to) => {
  const next = movedPath(to.path)
  if (next) return navigateTo({ path: next, query: to.query, hash: to.hash }, { replace: true })
})
