import { ref, onMounted, onUnmounted } from 'vue'
import { gateway } from './core'
export const role = location.pathname.startsWith('/doctor') ? 'doctor' : 'patient'
export const key = role + '_token'
export const token = localStorage.getItem(key)
export const login = location.pathname === '/' + role + '/login'
if (!login && (!token || location.pathname !== '/' + role))
  location.replace('/' + role + (token ? '' : '/login'))
export const api = gateway(role, token)
export const busy = ref(false),
  error = ref('')
export function logout() {
  if (localStorage.getItem(key) === token) {
    localStorage.removeItem(key)
    localStorage.removeItem(role + '_name')
  }
  location.replace('/' + role + '/login')
}
window.addEventListener('storage', (e) => {
  if (!e.key || e.key === key) location.reload()
})
export function report(e) {
  if (!login && e.status === 401) return logout()
  error.value = e.message
  if (e.code === 50301 && role === 'doctor') alert(e.message)
}
export async function run(task) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await task()
  } catch (e) {
    report(e)
  } finally {
    busy.value = false
  }
}
export function poll(task) {
  let running = false
  const timer = setInterval(async () => {
    if (busy.value || running) return
    running = true
    try {
      await task()
    } catch (e) {
      report(e)
    } finally {
      running = false
    }
  }, 2500)
  onUnmounted(() => clearInterval(timer))
}
export function initial(task) {
  onMounted(() => run(task))
}
