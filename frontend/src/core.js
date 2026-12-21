export const states = {
  S_WAIT_DOCTOR: '待医生回复',
  S1_CONSULTING: '等待患者回复',
  S_WAIT_EXAM: '待上传检查',
  S_BUSY: '药房维护中',
  S4_WAIT_PAY: '待支付',
  S5_PAID_DISPENSED: '已支付',
  S_EMERGENCY: '急症提醒',
  S4_COMPLETED: '已完成',
  S0_LOAD_RECORD: '读取病历',
  S2_QUERY_DRUG: '查询药品',
  S3_PRESCRIBE: '生成处方',
}
export const polling = ['S_WAIT_DOCTOR', 'S0_LOAD_RECORD', 'S2_QUERY_DRUG', 'S3_PRESCRIBE']
export const active = ['S_WAIT_DOCTOR', 'S1_CONSULTING']
export function queue(rows) {
  return rows
    .filter((r) => active.includes(r.fsm_state))
    .sort(
      (a, b) =>
        active.indexOf(a.fsm_state) - active.indexOf(b.fsm_state) ||
        b.updated_at_ms - a.updated_at_ms,
    )
}
export const split = (s) =>
  s
    .split(/[，,、\n]/)
    .map((t) => t.trim())
    .filter(Boolean)
export const date = (t) => new Date(Number(t)).toLocaleString('zh-CN', { hour12: false })
export function money(n) {
  const v = BigInt(n ?? 0)
  const s = (v < 0 ? -v : v).toString().padStart(3, '0')
  return (v < 0 ? '−' : '') + '¥' + s.slice(0, -2) + '.' + s.slice(-2)
}
export function cents(str) {
  if (!/^\d+(\.\d{1,2})?$/.test(str)) throw Error('金额最多两位小数')
  const [units, fraction = ''] = str.split('.')
  const n = Number(units + fraction.padEnd(2, '0'))
  if (!Number.isSafeInteger(n) || !n) throw Error('请输入有效正金额')
  return n
}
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
    const code = Number(json.code ?? json.base?.code ?? 0)
    if (!res.ok || code)
      throw Object.assign(
        Error(
          code === 50301
            ? busyMessage
            : json.msg || json.message || json.base?.msg || '请求失败 ' + res.status,
        ),
        { code, status: res.status },
      )
    return json.data ?? json
  }
}
