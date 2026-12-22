export const busyMessage = '药房缓存预热维护中，请 3 秒后重试'
export function gateway(role, token, send = fetch) {
  return async function request(path, body, method = body ? 'POST' : 'GET') {
    const auth = path.startsWith('/auth/')
    if (
      auth
        ? !path.startsWith('/auth/' + role + '/')
        : role === 'doctor'
          ? !path.startsWith('/doctor/') && !(method === 'GET' && path.startsWith('/media/images/'))
          : path.startsWith('/doctor/')
    )
      throw Error('角色与接口不匹配')
    const headers = auth ? {} : { Authorization: 'Bearer ' + token }
    if (body && !(body instanceof FormData)) {
      headers['Content-Type'] = 'application/json'
      body = JSON.stringify(body)
    }
    const res = await send('/v1' + path, {
      method,
      headers,
      body,
      signal: AbortSignal.timeout(45000),
      cache: 'no-store',
    })
    if (res.ok && res.headers.get('content-type')?.startsWith('image/')) return res.blob()
    const json = await res.json().catch(() => ({}))
    const code = Number(json.code ?? 0)
    if (!res.ok || code)
      throw Object.assign(
        Error(code === 50301 ? busyMessage : json.msg || '请求失败 ' + res.status),
        {
          code,
          status: res.status,
          authFailed: Boolean(res.headers.get('www-authenticate')?.startsWith('Bearer')),
        },
      )
    return json.data
  }
}
