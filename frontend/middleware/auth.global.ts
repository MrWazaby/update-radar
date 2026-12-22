export default defineNuxtRouteMiddleware((to) => {
  if (import.meta.server) return
  const auth = useAuth()
  auth.init()
  if (!auth.user.value && to.path !== '/login') return navigateTo('/login')
  if (auth.user.value && to.path === '/login') return navigateTo('/')
})
