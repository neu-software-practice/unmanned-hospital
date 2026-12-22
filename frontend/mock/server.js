// Development-only HTTP fixture. All state disappears when Vite restarts.
import { randomUUID } from 'node:crypto'
import { active, queue } from '../src/consultation.js'
import { splitList } from '../src/formats.js'
const id = (prefix) => prefix + '_' + randomUUID().slice(0, 12)
const now = () => Date.now()
function check(ok, msg = '参数有误', code = 40001, extra) {
  if (!ok) throw Object.assign(Error(msg), { code }, extra)
}
const doctors = [
  [
    'zhang',
    '张文远',
    '主任医师',
    '全科/呼吸内科',
    '发热 咳嗽 咽痛 上呼吸道感染 常见病综合诊疗 慢病管理',
  ],
  ['li', '李舒雅', '副主任医师', '皮肤科', '皮疹 湿疹 荨麻疹 皮肤瘙痒 过敏性皮炎'],
  ['zhao', '赵明哲', '主治医师', '皮肤科', '皮疹 皮肤感染 接触性皮炎 湿疹 外伤红肿'],
  ['wang', '王建国', '副主任医师', '消化内科', '腹痛 腹泻 胃炎 消化不良 恶心呕吐'],
]
export function hospital() {
  const staff = doctors.map(([user, name, title, department, tags], i) => ({
    username: 'doc_' + user,
    doctor_id: 'DOC_00' + (i + 1),
    name,
    title,
    department,
    specialties: tags.split(' '),
    online_status: 1,
    max_concurrent: 5,
  }))
  const users = [],
    tokens = new Map(),
    sessions = [],
    images = new Map(),
    orders = new Map()
  const drugs = [
    ['阿莫西林胶囊', '0.25g × 24粒', 1800],
    ['氯雷他定片', '10mg × 10片', 2500],
    ['布洛芬缓释胶囊', '0.3g × 24粒', 2200],
  ].map(([name, spec, unit_price_cents], i) => ({
    drug_id: i + 1,
    name,
    spec,
    unit_price_cents,
    status: 1,
    stock: 60,
  }))
  function register(username, password, balance_cents = 0, init = false) {
    const patient_id = 'P' + (10001 + users.length)
    const p = {
      username,
      password,
      patient_id,
      profile: {
        patient_id,
        is_initialized: init,
        age: init ? 35 : 0,
        gender: '',
        allergies: [],
        chronic_diseases: [],
      },
      account: { patient_id, balance_cents, auto_deduct: true, recent_ledgers: [] },
      requests: new Set(),
    }
    users.push(p)
    return p
  }
  const zhang = register('patient_zhang', '123456', 50000, true)
  Object.assign(zhang.profile, { allergies: ['青霉素'], chronic_diseases: ['2型糖尿病'] })
  register('patient_li', '123456', 1000, true)
  const owner = (s) => users.find((p) => p.patient_id === s.patient_id)
  const assigned = (d) =>
    sessions.filter((s) => s.doctor_id === d.doctor_id && active.includes(s.fsm_state))
  const online = () => staff.filter((d) => d.online_status)
  const brief = (s) => ({
    session_id: s.session_id,
    doctor_name: s.doctor_name,
    consult_mode: s.consult_mode,
    chief_complaint: s.chief_complaint,
    final_state: s.fsm_state,
    diagnosis_summary: s.diagnosis,
    created_at_ms: s.created_at_ms,
  })
  const step = (s) => ({
    session_id: s.session_id,
    fsm_state: s.fsm_state,
    action_kind: s.action_kind,
    reply_text: s.reply_text,
    prescription: s.prescription,
    exam_advice: s.exam_advice,
    consult_mode: s.consult_mode,
    doctor_name: s.doctor_name,
    doctor_id: s.doctor_id,
  })
  function ledger(p, delta_cents, change_type, related_order_no = '') {
    const a = p.account
    a.balance_cents += delta_cents
    a.recent_ledgers.unshift({
      ledger_id: id('LDG'),
      delta_cents,
      change_type,
      related_order_no,
      balance_after_cents: a.balance_cents,
      created_at_ms: now(),
    })
  }
  function pay(order, use) {
    const s = sessions.find((s) => s.session_id === order.session_id),
      p = owner(s)
    check(order.status === 'UNPAID')
    const items = s.prescription.items
    check(
      items.every((i) => drugs[i.drug_id - 1].stock >= i.boxes),
      '库存不足',
      40902,
    )
    for (const item of items) drugs[item.drug_id - 1].stock -= item.boxes
    order.balance_paid_cents = use ? Math.min(p.account.balance_cents, order.total_amount_cents) : 0
    order.channel_paid_cents = order.total_amount_cents - order.balance_paid_cents
    if (order.balance_paid_cents) ledger(p, -order.balance_paid_cents, 'ORDER_PAY', order.order_no)
    order.status = 'PAID'
    order.pickup_code = 'PICK-' + randomUUID().slice(0, 6).toUpperCase()
    s.fsm_state = 'S5_PAID_DISPENSED'
    Object.assign(s.prescription, {
      pay_status: 'PAID',
      pickup_code: order.pickup_code,
      balance_paid_cents: order.balance_paid_cents,
      current_balance_cents: p.account.balance_cents,
    })
  }
  function decide(s, b) {
    const kind = b.action_kind,
      p = owner(s)
    let state, reply
    if (kind === 'PRESCRIBE') {
      check(b.rx_items?.length && b.diagnosis && b.advice)
      const items = b.rx_items.map((i) => {
        const d = drugs.find((d) => d.drug_id === i.drug_id)
        check(d && i.boxes > 0 && i.boxes <= d.stock, '库存不足', 40902)
        check(
          !p.profile.allergies.some(
            (a) => d.name.includes(a) || (a.includes('青霉素') && d.drug_id === 1),
          ),
          '过敏风险，处方已拦截',
        )
        return { ...i, drug_name: d.name, spec: d.spec, unit_price_cents: d.unit_price_cents }
      })
      const total_amount_cents = items.reduce((n, i) => n + i.boxes * i.unit_price_cents, 0)
      const order = {
        order_no: id('ORD'),
        session_id: s.session_id,
        prescription_id: id('RX'),
        total_amount_cents,
        status: 'UNPAID',
      }
      orders.set(order.order_no, order)
      s.prescription = {
        items,
        total_amount_cents,
        diagnosis: b.diagnosis,
        basis: b.basis,
        advice: b.advice,
        pay_order_no: order.order_no,
        prescription_id: order.prescription_id,
        pay_status: 'UNPAID',
      }
      if (p.account.auto_deduct && p.account.balance_cents >= total_amount_cents) pay(order, true)
      state = order.status === 'PAID' ? 'S5_PAID_DISPENSED' : 'S4_WAIT_PAY'
      reply = '处方已开具'
    } else if (kind === 'ASK') {
      check(b.question)
      state = 'S1_CONSULTING'
      reply = b.question
    } else if (kind === 'ADVISE_EXAM') {
      check(b.exam_advice)
      state = 'S_WAIT_EXAM'
      reply = '请上传检查结果'
    } else if (kind === 'ADVICE_ONLY') {
      check(b.advice && b.diagnosis)
      state = 'S4_COMPLETED'
      reply = b.diagnosis + ' · ' + b.advice
    } else if (kind === 'EMERGENCY') {
      state = 'S_EMERGENCY'
      reply = '模拟急症提醒'
    } else {
      state = 'S_WAIT_DOCTOR'
      reply = ''
    }
    Object.assign(s, {
      fsm_state: state,
      reply_text: reply,
      action_kind: kind,
      exam_advice: b.exam_advice,
      advice: b.advice,
      diagnosis: b.diagnosis,
      updated_at_ms: now(),
    })
    if (reply)
      s.messages.push({ role: 'assistant', content: reply, created_at_ms: now(), media_ids: [] })
    return step(s)
  }
  function advance(s, role, content, media_ids = []) {
    check(content || media_ids.length)
    check(
      media_ids.length <= 3 && media_ids.every((i) => images.get(i)?.patient_id === s.patient_id),
    )
    s.messages.push({ role, content, media_ids, created_at_ms: now() })
    if (s.consult_mode === 'HUMAN') return decide(s, { action_kind: 'WAIT_DOCTOR' })
    if (content.includes('急症')) return decide(s, { action_kind: 'EMERGENCY' })
    if (content.includes('检查') && role !== 'exam_upload')
      return decide(s, {
        action_kind: 'ADVISE_EXAM',
        exam_advice: {
          preliminary_judgment: '模拟检查',
          suggested_exams: ['血常规'],
          advice: '演示用',
        },
      })
    if (s.messages.length === 1)
      return decide(s, { action_kind: 'ASK', question: '症状持续多久了？' })
    if (s.chief_complaint.includes('开方'))
      return decide(s, {
        action_kind: 'PRESCRIBE',
        diagnosis: '演示处方',
        advice: '仅供测试',
        rx_items: [{ drug_id: 2, boxes: 1, dosage: '模拟', frequency: '模拟', duration: '模拟' }],
      })
    return decide(s, {
      action_kind: 'ADVICE_ONLY',
      diagnosis: '演示已完成',
      advice: '模拟医嘱，仅供测试',
    })
  }
  return async function handle(method, url, authorization, body = {}) {
    const { pathname, searchParams } = new URL(url, 'http://localhost')
    const key = method + ' ' + pathname.slice(3)
    if (
      [
        'POST /auth/patient/login',
        'POST /auth/doctor/login',
        'POST /auth/patient/register',
      ].includes(key)
    ) {
      const { username, password } = body
      check(username && password)
      const doctor = key === 'POST /auth/doctor/login'
      let user = (doctor ? staff : users).find((u) => u.username === username)
      if (key === 'POST /auth/patient/register') {
        check(!user, '账号已存在')
        user = register(username, password)
      }
      check(user && password === (doctor ? '123456' : user.password), '账号或密码错误', 40101)
      const token = randomUUID()
      tokens.set('Bearer ' + token, { user, role: doctor ? 'doctor' : 'patient' })
      return doctor
        ? { doctor_token: token, doctor: user }
        : {
            patient_token: token,
            username,
            patient_id: user.patient_id,
            is_initialized: user.profile.is_initialized,
          }
    }
    const session = tokens.get(authorization)
    check(session, '登录已失效', 40101, { authFailed: true })
    const { user: u, role } = session
    if (key.startsWith('GET /media/images/')) {
      const img = images.get(pathname.split('/').at(-1))
      check(
        img &&
          (u.patient_id === img.patient_id ||
            (role === 'doctor' && assigned(u).some((s) => s.patient_id === img.patient_id))),
        '图片不可用',
        40401,
      )
      return img.file
    }
    check((role === 'doctor') === pathname.startsWith('/v1/doctor/'), '身份不符', 40101, {
      authFailed: true,
    })
    if (key === 'POST /media/images') {
      const file = body.get('file')
      check(file?.type.startsWith('image/') && file.size <= 5 * 1024 * 1024)
      const media_id = id('IMG')
      images.set(media_id, { file, patient_id: u.patient_id })
      return { media_id }
    }
    if (key === 'GET /doctor/me') return { doctor: u }
    if (key === 'PUT /doctor/me/status') {
      u.online_status = body.online_status
      return { doctor: u }
    }
    if (key === 'GET /doctor/sessions') {
      const list = queue(assigned(u)).map((s) => ({
        ...brief(s),
        patient_id: s.patient_id,
        fsm_state: s.fsm_state,
        last_message: s.messages.at(-1).content,
        has_images: s.messages.some((m) => m.media_ids.length),
        updated_at_ms: s.updated_at_ms,
      }))
      return { active_count: list.length, sessions: list }
    }
    if (key === 'GET /doctor/drugs/specs') {
      const names = splitList(searchParams.get('names') || '')
      check(!names.includes('维护'), '维护', 50301)
      return { drugs: drugs.filter((d) => names.includes(d.name)) }
    }
    const route = pathname.match(
      /^\/v1\/(doctor|consult)\/(?:patients\/([^/]+)\/)?sessions\/([^/]+)(?:\/([^/]+))?$/,
    )
    if (route) {
      const [, domain, pid, sid, action] = route
      const s = sessions.find((s) => s.session_id === sid)
      check(s, '会话不存在', 40401)
      const p = owner(s)
      if (domain === 'doctor') {
        check(
          pid
            ? pid === p.patient_id && assigned(u).some((a) => a.patient_id === pid)
            : s.doctor_id === u.doctor_id,
          '无权访问',
          40101,
        )
        if (method === 'POST' && action === 'decide') {
          check(
            s.fsm_state === 'S_WAIT_DOCTOR' &&
              ['ASK', 'ADVISE_EXAM', 'PRESCRIBE', 'ADVICE_ONLY'].includes(body.action_kind),
          )
          return decide(s, body)
        }
        if (method === 'GET' && !pid && !action) {
          const past_visits = sessions
            .filter((t) => owner(t) === p && t.created_at_ms < s.created_at_ms)
            .slice(0, 10)
            .map((t) => ({ ...brief(t), fsm_state: t.fsm_state, diagnosis: t.diagnosis }))
          return {
            session_id: sid,
            patient_id: p.patient_id,
            fsm_state: s.fsm_state,
            chief_complaint: s.chief_complaint,
            messages: s.messages,
            patient_record_json: JSON.stringify({
              ...p.profile,
              past_visits,
              recent_exams:
                p === zhang
                  ? [{ exam_name: '血常规', reported_at: '2025-01-01', summary: '演示报告' }]
                  : [],
            }),
          }
        }
      } else {
        check(u === p && !pid, '无权访问', 40101)
        if (method === 'GET' && action === 'live') return step(s)
        if (method === 'POST' && action === 'chat') {
          check(s.fsm_state === 'S1_CONSULTING')
          return advance(s, 'patient', body.message, body.media_ids)
        }
        if (method === 'POST' && action === 'exam-results') {
          check(s.fsm_state === 'S_WAIT_EXAM')
          return advance(
            s,
            'exam_upload',
            body.exam_results.map((e) => e.summary).join(' '),
            body.media_ids,
          )
        }
      }
      if (method === 'GET' && !action)
        return {
          ...brief(s),
          messages: s.messages,
          prescription: s.prescription,
          exam_advice: s.exam_advice,
          diagnosis: s.diagnosis,
          advice: s.advice,
        }
    }
    if (key === 'GET /records/profile') return { profile: u.profile }
    if (key === 'PUT /records/profile') {
      Object.assign(u.profile, body, { is_initialized: true })
      return { profile: u.profile }
    }
    if (key === 'GET /records/me') {
      const start = Number(searchParams.get('offset'))
      return {
        sessions: sessions
          .filter((s) => owner(s) === u)
          .slice(start, start + Number(searchParams.get('limit') || 20))
          .map(brief),
      }
    }
    if (key === 'GET /doctors') return { doctors: online() }
    if (key === 'POST /consult/triage') {
      check(body.chief_complaint)
      const dept = /疹|痒|皮肤/.test(body.chief_complaint)
        ? '皮肤科'
        : /胃|腹|吐/.test(body.chief_complaint)
          ? '消化内科'
          : '全科/呼吸内科'
      const list = online()
        .map((d) => {
          const active_count = assigned(d).length
          const match = d.department === dept
          return {
            ...d,
            active_count,
            load_level: active_count === 0 ? 'IDLE' : active_count >= 5 ? 'BUSY' : 'NORMAL',
            final_score: (match ? 70 : 10) + Math.max(0, 30 - 6 * active_count),
            match_reason:
              (match ? '专业匹配' : '其他在线医生') + '，当前在诊 ' + active_count + ' 人',
          }
        })
        .sort((a, b) => b.final_score - a.final_score)
      if (list.length) list[0].recommended = true
      return { triage_department: dept, triage_summary: '按主攻领域与在诊人数排序', doctors: list }
    }
    if (key === 'POST /consult/sessions') {
      const { chief_complaint, doctor_id, consult_mode, media_ids } = body
      const doctor = online().find((d) => d.doctor_id === doctor_id)
      check(
        chief_complaint?.trim() &&
          chief_complaint.length <= 2000 &&
          (consult_mode === 'AI' || (doctor && consult_mode === 'HUMAN')),
      )
      const s = {
        session_id: id('SES'),
        patient_id: u.patient_id,
        chief_complaint,
        doctor_id,
        consult_mode,
        doctor_name: doctor?.name || 'AI 诊疗引擎',
        messages: [],
        created_at_ms: now(),
      }
      const result = advance(s, 'patient', chief_complaint, media_ids)
      sessions.unshift(s)
      return result
    }
    if (key === 'GET /billing/account') return u.account
    if (key === 'PUT /billing/account/settings') {
      u.account.auto_deduct = body.auto_deduct
      return u.account
    }
    if (['POST /billing/account/recharge', 'POST /billing/account/withdraw'].includes(key)) {
      const { request_id, amount_cents } = body
      if (u.requests.has(request_id)) return u.account
      check(request_id && Number.isSafeInteger(amount_cents) && amount_cents >= 0)
      const recharge = key === 'POST /billing/account/recharge'
      check(
        recharge ? amount_cents > 0 : amount_cents <= u.account.balance_cents,
        '金额无效或余额不足',
      )
      ledger(
        u,
        recharge ? amount_cents : -(amount_cents || u.account.balance_cents),
        recharge ? 'RECHARGE' : 'BALANCE_WITHDRAW',
      )
      u.requests.add(request_id)
      return u.account
    }
    const match = pathname.match(/^\/v1\/billing\/orders\/([^/]+)(?:\/(pay|pickup|refund))?$/)
    if (match) {
      const [, no, action] = match,
        o = orders.get(no),
        s = sessions.find((t) => t.session_id === o?.session_id)
      check(s && owner(s) === u, '订单不存在', 40401)
      if (!action && method === 'GET') return o
      check(method === 'POST' && action)
      if (action === 'pay') pay(o, body.use_balance)
      else {
        check(o.status === 'PAID', '订单状态已变更')
        if (action === 'pickup') {
          check(body.pickup_code === o.pickup_code)
          o.status = 'PICKED_UP'
        } else {
          if (o.balance_paid_cents) ledger(u, o.balance_paid_cents, 'ORDER_REFUND', no)
          for (const i of s.prescription.items) drugs[i.drug_id - 1].stock += i.boxes
          o.status = 'REFUNDED'
        }
        o.pickup_code = ''
        s.prescription.pickup_code = ''
      }
      return o
    }
    check(false, '未知接口 ' + key, 40401)
  }
}
export function middleware() {
  const handle = hospital()
  return async (req, res, next) => {
    if (!req.url.startsWith('/v1/')) return next()
    res.setHeader('Cache-Control', 'no-store')
    res.setHeader('Content-Type', 'application/json; charset=utf-8')
    try {
      let body
      if (req.method !== 'GET') {
        const request = new Request('http://localhost' + req.url, {
          method: req.method,
          headers: req.headers,
          body: req,
          duplex: 'half',
        })
        body = req.headers['content-type']?.includes('multipart')
          ? await request.formData()
          : await request.json()
      }
      const data = await handle(req.method, req.url, req.headers.authorization, body)
      if (data instanceof Blob) {
        res.setHeader('Content-Type', data.type)
        res.end(Buffer.from(await data.arrayBuffer()))
      } else res.end(JSON.stringify({ code: 0, msg: 'ok', data }))
    } catch (e) {
      res.statusCode = e.code === 40101 ? 401 : 400
      if (e.authFailed) res.setHeader('WWW-Authenticate', 'Bearer')
      res.end(JSON.stringify({ code: Number(e.code) || 50001, msg: e.message }))
    }
  }
}
