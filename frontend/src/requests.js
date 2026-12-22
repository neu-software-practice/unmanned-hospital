import { ref, onMounted, onUnmounted } from 'vue'
import { isLoginPage, role, logout } from './auth'
export const busy = ref(false),
  error = ref('')
export function report(e) {
  if (!isLoginPage && e.status === 401 && e.authFailed) return logout()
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
