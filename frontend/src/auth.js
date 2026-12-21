import { gateway } from './gateway'
export const role = location.pathname.startsWith('/doctor') ? 'doctor' : 'patient'
const tokenKey = role + '_token'
const token = localStorage.getItem(tokenKey)
export const isLoginPage = location.pathname === '/' + role + '/login'
if (!isLoginPage && (!token || location.pathname !== '/' + role))
  location.replace('/' + role + (token ? '' : '/login'))
export const api = gateway(role, token)
const nameKey = role + '_name'
export const displayName = localStorage.getItem(nameKey)
export async function authenticate(action, username, password) {
  const data = await api('/auth/' + role + '/' + action, { username, password })
  const jwt = data[tokenKey] || data.token
  if (!jwt) throw Error('未收到登录令牌')
  localStorage.setItem(nameKey, username)
  localStorage.setItem(tokenKey, jwt)
  location.replace('/' + role)
}
export function logout() {
  if (localStorage.getItem(tokenKey) === token) {
    localStorage.removeItem(tokenKey)
    localStorage.removeItem(nameKey)
  }
  location.replace('/' + role + '/login')
}
window.addEventListener('storage', (e) => {
  if (!e.key || e.key === tokenKey) location.reload()
})
