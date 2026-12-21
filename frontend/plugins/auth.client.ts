export default defineNuxtPlugin(() => {
  const auth = useAuth()
  auth.init()
  window.addEventListener('update-radar:unauthorized', () => {
    auth.clear()
    navigateTo('/login')
  })
})
