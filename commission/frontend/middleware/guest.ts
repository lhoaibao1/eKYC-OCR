// The sign-in page: someone already signed in goes straight to the report.
export default defineNuxtRouteMiddleware(async () => {
  const session = useSessionStore()
  await session.load()
  if (session.user) return navigateTo("/bi")
})
