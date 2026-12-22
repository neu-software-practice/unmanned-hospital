import { test } from 'node:test'
import assert from 'node:assert/strict'
import { gateway } from '../src/gateway.js'
import { money, cents } from '../src/formats.js'
import { queue } from '../src/consultation.js'
import { hospital } from '../mock/server.js'
test('整数分精确转换，拒绝负数与非法小数位', () => {
  assert.equal(cents('19.90'), 1990)
  assert.equal(money(-7), '−¥0.07')
  assert.equal(money('99999999999999999'), '¥999999999999999.99')
  for (const v of ['-1', '0', '1e2', '1.234', '99999999999999999999']) assert.throws(() => cents(v))
})
test('会话仅展示两个活跃态且先处理红点', () => {
  const rows = ['S1_CONSULTING', 'S_WAIT_EXAM', 'S_WAIT_DOCTOR', 'S4_WAIT_PAY'].map(
    (fsm_state) => ({ fsm_state }),
  )
  assert.deepEqual(queue(rows), [rows[2], rows[0]])
})
test('登录无令牌，按角色隔离请求，50301 提示重试', async () => {
  const calls = []
  const send = async (url, init) => {
    calls.push([url, init.headers.Authorization])
    return Response.json(url.endsWith('live') ? { code: 50301 } : { code: 0, data: {} })
  }
  const p = gateway('patient', 'P', send),
    d = gateway('doctor', 'D', send)
  await p('/auth/patient/login', {})
  await p('/doctors?online_only=true')
  await d('/doctor/me')
  await assert.rejects(() => p('/doctor/me'))
  await assert.rejects(() => d('/billing/account'))
  await assert.rejects(() => p('/consult/sessions/SES_1/live'), /3 秒/)
  assert.deepEqual(
    calls.map((c) => c[1]),
    [undefined, 'Bearer P', 'Bearer D', 'Bearer P'],
  )
})
test('会话写入返回维护状态时，患者和医生都收到同一网关错误码', async () => {
  const send = async () =>
    Response.json(
      { code: 50301, msg: 'cache unavailable', data: { fsm_state: 'S_BUSY' } },
      { status: 503 },
    )
  for (const [role, path] of [
    ['patient', '/consult/sessions'],
    ['doctor', '/doctor/sessions/SES_1/decide'],
  ]) {
    const api = gateway(role, 'token', send)
    await assert.rejects(api(path, {}), { code: 50301, status: 503, message: /3 秒/ })
  }
})
async function client(handle, role, username) {
  const data = await handle('POST', '/v1/auth/' + role + '/login', '', {
    username,
    password: '123456',
  })
  return (path, body, method = body ? 'POST' : 'GET') =>
    handle(method, '/v1' + path, 'Bearer ' + data[role + '_token'], body)
}
test('同科室分流、多人切换、挂起释放负载、回传与历史穿透', async () => {
  const h = hospital(),
    p = await client(h, 'patient', 'patient_zhang'),
    p2 = await client(h, 'patient', 'patient_li'),
    d = await client(h, 'doctor', 'doc_li')
  const body = { chief_complaint: '手背红疹', media_ids: [] }
  const match = async () => (await p('/consult/triage', body)).doctors[0].doctor_id
  assert.equal(await match(), 'DOC_002')
  const start = (user) =>
    user('/consult/sessions', { ...body, consult_mode: 'HUMAN', doctor_id: 'DOC_002' })
  const a = await start(p)
  assert.equal(await match(), 'DOC_003')
  await d('/doctor/sessions/' + a.session_id + '/decide', { action_kind: 'ASK', question: '模拟' })
  const b = await start(p2)
  assert.deepEqual(
    (await d('/doctor/sessions')).sessions.map((s) => s.session_id),
    [b.session_id, a.session_id],
  )
  await d('/doctor/sessions/' + b.session_id + '/decide', {
    action_kind: 'ADVISE_EXAM',
    exam_advice: { suggested_exams: ['模拟'] },
  })
  assert.equal((await d('/doctor/sessions')).active_count, 1)
  await p2('/consult/sessions/' + b.session_id + '/exam-results', {
    exam_results: [{ summary: '模拟结果' }],
  })
  assert.equal((await d('/doctor/sessions')).active_count, 2)
  assert.equal((await d('/doctor/patients/P10001/sessions/' + a.session_id)).messages.length, 2)
  await assert.rejects(() => p2('/consult/sessions/' + a.session_id))
  await assert.rejects(() => p('/doctor/me'))
})
test('401 区分令牌失效（WWW-Authenticate）与资源无权', async () => {
  const expired = gateway('doctor', 'D', async () =>
    Response.json(
      { code: 40101, msg: 'unauthorized' },
      { status: 401, headers: { 'WWW-Authenticate': 'Bearer' } },
    ),
  )
  await assert.rejects(() => expired('/doctor/sessions'), {
    code: 40101,
    status: 401,
    authFailed: true,
  })
  const denied = gateway('doctor', 'D', async () =>
    Response.json({ code: 40101, msg: 'unauthorized' }, { status: 401 }),
  )
  await assert.rejects(() => denied('/doctor/patients/P1/sessions/S1'), {
    code: 40101,
    status: 401,
    authFailed: false,
  })
})
test('直付不动余额，取药后拒绝退单，充值按 request_id 幂等', async () => {
  const p = await client(hospital(), 'patient', 'patient_li')
  const req = { amount_cents: 100, request_id: '1', channel: 'mockpay' }
  await p('/billing/account/recharge', req)
  await p('/billing/account/recharge', req)
  await p('/billing/account/settings', { auto_deduct: false }, 'PUT')
  const s = await p('/consult/sessions', { chief_complaint: '开方', consult_mode: 'AI' })
  const { prescription } = await p('/consult/sessions/' + s.session_id + '/chat', {
    message: '模拟',
  })
  const path = '/billing/orders/' + prescription.pay_order_no
  const { pickup_code } = await p(path + '/pay', { channel: 'mockpay', use_balance: false })
  assert.equal((await p('/billing/account')).balance_cents, 1100)
  await p(path + '/pickup', { pickup_code })
  await assert.rejects(() => p(path + '/refund', {}))
  assert.equal((await p(path)).status, 'PICKED_UP')
})
