<script setup>
import { computed, ref } from 'vue'
import {
  HeartPulse,
  MessagesSquare,
  Pill,
  Wallet,
  Files,
  Camera,
  LogOut,
  Bot,
  Stethoscope,
} from '@lucide/vue'
import { api, displayName, logout } from './auth'
import { busy, error, initial, poll, report, run } from './requests'
import { busyMessage } from './gateway'
import { polling, states } from './consultation'
import { cents, formatDate, money, splitList } from './formats'
import Modal from './Modal.vue'
import Thread from './Thread.vue'
import Order from './Order.vue'
const tabs = {
  consult: { label: '智能诊室', icon: MessagesSquare },
  orders: { label: '处方与取药', icon: Pill },
  wallet: { label: '预存钱包', icon: Wallet },
  records: { label: '电子病历', icon: Files },
}
const dialogTitles = {
  profile: '健康档案',
  triage: '推荐医生',
  directory: '在线医生',
  recharge: '充值',
  withdraw: '退余额',
}
const tab = ref('consult'),
  modal = ref(''),
  profile = ref({}),
  account = ref({}),
  draft = ref({}),
  amount = ref('')
const billing = '/billing/account',
  consult = '/consult/sessions'
const session = ref(null),
  state = computed(() => session.value?.fsm_state)
const examName = ref(''),
  examDate = ref('')
const text = ref(''),
  media = ref([]),
  triage = ref(),
  choice = ref(''),
  doctors = ref([])
const records = ref([]),
  orders = ref([]),
  more = ref(false),
  retry = ref()
let requestId,
  revision = 0,
  requestAmount
async function wallet() {
  account.value = await api(billing)
}
function refresh() {
  wallet().catch(report)
}
function edit() {
  const p = profile.value
  draft.value = {
    age: p.age || 0,
    gender: p.gender || '',
    allergies: p.allergies?.join('，') || '',
    chronic_diseases: p.chronic_diseases?.join('，') || '',
  }
  modal.value = 'profile'
}
initial(async () => {
  profile.value = (await api('/records/profile')).profile
  const key = 'reminded:' + profile.value.patient_id
  if (profile.value.is_initialized === false && !localStorage.getItem(key)) {
    localStorage.setItem(key, '1')
    edit()
  }
  await wallet()
})
function save() {
  run(async () => {
    const d = draft.value
    const data = await api(
      '/records/profile',
      { ...d, allergies: splitList(d.allergies), chronic_diseases: splitList(d.chronic_diseases) },
      'PUT',
    )
    profile.value = data.profile
    modal.value = ''
  })
}
function openTransfer(action) {
  amount.value = ''
  requestId = crypto.randomUUID()
  requestAmount = undefined
  modal.value = action
}
function transfer(all = false) {
  run(async () => {
    const amount_cents = all ? 0 : cents(amount.value)
    if (requestAmount !== undefined && requestAmount !== amount_cents)
      requestId = crypto.randomUUID()
    requestAmount = amount_cents
    const action = modal.value
    await api(billing + '/' + action, {
      amount_cents,
      request_id: requestId,
      ...(action === 'recharge' ? { channel: 'mockpay' } : {}),
    })
    modal.value = ''
    await wallet()
  })
}
function toggle() {
  run(async () => {
    await api(billing + '/settings', { auto_deduct: !account.value.auto_deduct }, 'PUT')
    await wallet()
  })
}
function clearDraft() {
  text.value = ''
  media.value = []
  retry.value = null
  examDate.value = ''
  examName.value = ''
}
function reset() {
  ++revision
  clearDraft()
  text.value = session.value?.chief_complaint || ''
  media.value = [...(session.value?.messages?.find((m) => m.role === 'patient')?.media_ids || [])]
  session.value = null
  error.value = ''
}
function upload(event) {
  const files = [...event.target.files]
  event.target.value = ''
  run(async () => {
    if (
      files.length + media.value.length > 3 ||
      files.some((f) => f.size > 5 * 1024 * 1024 || !f.type.startsWith('image/'))
    )
      throw Error('最多 3 张图片，每张不超过 5 MB')
    for (const file of files) {
      const data = new FormData()
      data.append('file', file)
      const { media_id } = await api('/media/images', data)
      if (!media_id) throw Error('上传失败')
      media.value.push(media_id)
    }
  })
}
function complaint() {
  if (!text.value.trim()) throw Error('请先填写主诉')
  return { chief_complaint: text.value.trim(), media_ids: [...media.value] }
}
function match() {
  run(async () => {
    triage.value = await api('/consult/triage', complaint())
    choice.value = triage.value.doctors?.[0]?.doctor_id || ''
    modal.value = 'triage'
  })
}
function directory() {
  run(async () => {
    doctors.value = (await api('/doctors?online_only=true')).doctors
    modal.value = 'directory'
  })
}
function append(data, old = session.value) {
  const messages = [...old.messages]
  if (data.reply_text)
    messages.push({ role: 'assistant', content: data.reply_text, created_at_ms: Date.now() })
  session.value = { ...old, ...data, messages, exam_advice: data.exam_advice }
  if (data.prescription) refresh()
}
function start(mode) {
  run(() =>
    submitTurn(
      consult,
      {
        ...complaint(),
        consult_mode: mode,
        ...(mode === 'HUMAN' ? { doctor_id: choice.value } : {}),
      },
      'patient',
    ),
  )
}
function reply() {
  run(() => {
    const message = text.value.trim()
    const media_ids = [...media.value]
    if (!message && !media_ids.length) throw Error('请填写内容或上传图片')
    const path = consult + '/' + session.value.session_id
    if (state.value !== 'S_WAIT_EXAM')
      return submitTurn(path + '/chat', { media_ids, message }, 'patient')
    if (message && (!examName.value.trim() || !examDate.value))
      throw Error('请填写检查名称和报告日期')
    const exam_results = message
      ? [{ exam_name: examName.value.trim(), summary: message, reported_at: examDate.value }]
      : []
    return submitTurn(path + '/exam-results', { media_ids, exam_results }, 'exam_upload')
  })
}
function submitTurn(path, body, role) {
  const content = text.value.trim()
  async function perform() {
    ++revision
    let data
    try {
      data = await api(path, body)
    } catch (e) {
      if (e.code === 50301) {
        retry.value = perform
        modal.value = ''
      }
      throw e
    }
    modal.value = ''
    const old = session.value || { chief_complaint: body.chief_complaint, messages: [] }
    old.messages.push({ role, content, media_ids: body.media_ids, created_at_ms: Date.now() })
    append(data, old)
    clearDraft()
  }
  return perform()
}
poll(async () => {
  if (!polling.includes(state.value)) return
  const rev = revision
  const data = await api(consult + '/' + session.value.session_id + '/live')
  if (rev === revision && data.fsm_state !== state.value) append(data)
})
async function list(extend = false) {
  if (!extend) {
    records.value = []
    orders.value = []
    more.value = false
  }
  const rows = (await api('/records/me?limit=20&offset=' + records.value.length)).sessions || []
  more.value = rows.length === 20
  records.value.push(...rows)
  if (tab.value === 'orders') {
    for (const r of rows.filter((r) =>
      ['S4_WAIT_PAY', 'S5_PAID_DISPENSED'].includes(r.final_state),
    )) {
      const { prescription } = await api(consult + '/' + r.session_id)
      if (prescription && !orders.value.some((o) => o.pay_order_no === prescription.pay_order_no))
        orders.value.push(prescription)
    }
    const rx = session.value?.prescription
    if (rx && !orders.value.some((o) => o.pay_order_no === rx.pay_order_no))
      orders.value.unshift(rx)
  }
}
function navigate(name) {
  tab.value = name
  if (name === 'wallet') run(wallet)
  if (name === 'orders' || name === 'records') run(() => list())
}
function open(r) {
  run(async () => {
    ++revision
    const path = consult + '/' + r.session_id
    const data = await api(path)
    const fsm_state = data.final_state
    session.value = { ...r, ...data, messages: data.messages || [], fsm_state }
    clearDraft()
    tab.value = 'consult'
    if ([...polling, 'S1_CONSULTING', 'S_WAIT_EXAM', 'S_BUSY'].includes(fsm_state)) {
      const live = await api(path + '/live')
      if (live.fsm_state !== fsm_state) append(live)
    }
  })
}
const ledgerNames = {
  RECHARGE: 'recharge',
  ORDER_PAY: '订单支付',
  ORDER_PAY_ROLLBACK: '支付撤销',
  ORDER_REFUND: '订单退款',
  BALANCE_WITHDRAW: 'withdraw',
}
</script>
<template>
  <header>
    <b class="brand"><HeartPulse /> 云诊室</b><b>{{ displayName }}</b>
    <button @click="edit" :disabled="busy">健康档案</button>
    <strong>预存 {{ money(account.balance_cents) }}</strong>
    <button @click="toggle" :disabled="busy">
      自动扣款 · {{ account.auto_deduct ? '开' : '关' }}
    </button>
    <button @click="openTransfer('recharge')" :disabled="busy">充值</button
    ><button @click="openTransfer('withdraw')" :disabled="busy">退余额</button>
    <button aria-label="退出登录" @click="logout"><LogOut /></button>
  </header>
  <main>
    <nav>
      <button
        v-for="(item, name) in tabs"
        :key="name"
        :class="{ selected: name === tab }"
        :disabled="busy"
        @click="navigate(name)"
      >
        <component :is="item.icon" />{{ item.label }}
      </button>
    </nav>
    <template v-if="tab === 'consult'">
      <div class="row" v-if="session">
        <h2>{{ session.doctor_name || 'AI 极速无人诊' }} · {{ states[state] }}</h2>
        <button :disabled="busy" @click="reset">＋ 开启新问诊会话</button>
      </div>
      <div v-else class="intro">
        <small>在线问诊</small>
        <h1>今天哪里不舒服？</h1>
        填写主诉后，选择 AI 问诊或匹配在线医生。
      </div>
      <Thread v-if="session" :view="session" />
      <div class="info" v-if="state === 'S_WAIT_DOCTOR'">
        {{ session.doctor_name }}医生正在审阅您的病历与图片…
      </div>
      <div
        v-if="state === 'S_EMERGENCY' || state === 'S4_COMPLETED'"
        :class="state === 'S_EMERGENCY' ? 'danger' : 'info'"
      >
        {{ states[state] }} ·
        {{ session.reply_text || session.advice || session.messages.at(-1)?.content }}
      </div>
      <Order
        v-if="session?.prescription"
        :key="session.prescription.pay_order_no"
        :rx="session.prescription"
        :balance="account.balance_cents"
        @refresh="refresh"
        @recharge="openTransfer('recharge')"
      />
      <section v-if="retry || state === 'S_BUSY'" class="warning">
        {{ busyMessage }}
        <p v-if="retry">{{ text }} · {{ media.length }} 张图片</p>
        <button :disabled="busy" @click="retry ? run(retry) : open(session)">
          {{ retry ? '重试发送' : '刷新会话' }}
        </button>
        <button
          v-if="retry"
          :disabled="busy"
          @click="
            () => {
              retry = null
              error = ''
            }
          "
        >
          编辑草稿
        </button>
      </section>
      <section
        v-else-if="!session || ['S1_CONSULTING', 'S_WAIT_EXAM'].includes(state)"
        class="panel stack"
      >
        <div class="wrap" v-if="state === 'S_WAIT_EXAM' && text.trim()">
          <label>检查名称<input v-model="examName" :disabled="busy" /></label>
          <label>报告日期<input type="date" v-model="examDate" :disabled="busy" /></label>
        </div>
        <textarea
          v-model="text"
          :disabled="busy"
          maxlength="2000"
          rows="4"
          :placeholder="
            !session
              ? '描述症状、持续时间及变化…'
              : state === 'S_WAIT_EXAM'
                ? '填写报告摘要或直接上传照片'
                : '回复接诊方…'
          "
        ></textarea>
        <div class="row">
          <label class="file"
            ><Camera /> {{ state === 'S_WAIT_EXAM' ? '上传检查报告 / 化验单照片' : '上传图片' }}
            {{ media.length }}/3<input
              type="file"
              accept="image/*"
              multiple
              hidden
              :disabled="busy"
              @change="upload"
          /></label>
          <small>{{ text.length }} / 2000</small>
        </div>
        <div v-if="media.length" class="wrap">
          <button v-for="(id, i) in media" :disabled="busy" @click="media.splice(i, 1)">
            图片 {{ i + 1 }} ×
          </button>
        </div>
        <div class="wrap" v-if="!session">
          <button class="primary" :disabled="busy" @click="start('AI')">
            <Bot />AI 极速无人诊
          </button>
          <button class="secondary" :disabled="busy" @click="match">
            <Stethoscope />智能匹配真人医生
          </button>
          <button :disabled="busy" @click="directory">在线医生</button>
        </div>
        <button v-else class="primary" :disabled="busy" @click="reply">
          {{ state === 'S_WAIT_EXAM' ? '提交报告继续诊断' : '发送' }}
        </button>
      </section>
    </template>
    <template v-else-if="tab === 'wallet'">
      <h2>预存钱包 · {{ money(account.balance_cents) }}</h2>
      <section class="panel">
        <h3>近期流水</h3>
        <p v-if="!account.recent_ledgers?.length">暂无流水</p>
        <div class="line row" v-for="l in account.recent_ledgers">
          <div>
            {{ ledgerNames[l.change_type] || l.change_type }} {{ l.related_order_no }}<br /><small
              >{{ formatDate(l.created_at_ms) }}　{{ l.remark }}</small
            >
          </div>
          <div>
            {{ money(l.delta_cents) }}<br /><small>余额 {{ money(l.balance_after_cents) }}</small>
          </div>
        </div>
      </section>
    </template>
    <section v-else class="stack">
      <h2>{{ tabs[tab].label }}</h2>
      <template v-if="tab === 'orders'"
        ><Order
          v-for="rx in orders"
          :key="rx.pay_order_no"
          :rx
          :balance="account.balance_cents"
          @refresh="refresh"
          @recharge="openTransfer('recharge')"
      /></template>
      <button v-else v-for="r in records" class="row" @click="open(r)" :disabled="busy">
        <div>
          {{ r.chief_complaint }} · {{ r.diagnosis_summary }}<br /><small
            >{{ formatDate(r.created_at_ms) }}　{{ r.doctor_name }}</small
          >
        </div>
        {{ states[r.final_state] }}
      </button>
      <p v-if="!busy && !(tab === 'orders' ? orders : records).length">暂无记录</p>
      <button v-if="more" :disabled="busy" @click="run(() => list(true))">加载更多</button>
    </section>
  </main>
  <Modal :busy v-model:error="error" v-if="modal" :title="dialogTitles[modal]" @close="modal = ''">
    <form v-if="modal === 'profile'" class="stack" @submit.prevent="save">
      <p>请完善过敏史和慢病信息。仅点击保存档案后上传。</p>
      <label
        >年龄<input type="number" min="0" max="150" required v-model.number="draft.age"
      /></label>
      <label>性别<input v-model="draft.gender" /></label>
      <label>过敏史<input v-model="draft.allergies" placeholder="多项以逗号分隔" /></label>
      <label>慢病<input v-model="draft.chronic_diseases" placeholder="多项以逗号分隔" /></label>
      <button class="primary" :disabled="busy">保存档案</button>
    </form>
    <div v-else-if="modal === 'triage'" class="stack">
      <p>{{ triage.triage_department }} · {{ triage.triage_summary }}</p>
      <label
        v-for="d in triage.doctors"
        class="choice"
        :class="{ selected: choice === d.doctor_id }"
      >
        <input type="radio" :value="d.doctor_id" v-model="choice" />{{ d.name }} ·
        {{ d.department }} · {{ d.title }}　<b>在诊 {{ d.active_count }} 人</b>
        <p>{{ d.specialties?.join(' / ') }}</p>
        <small>{{ d.match_reason }} · {{ d.final_score }} 分</small></label
      >
      <button class="primary" :disabled="busy || !choice" @click="start('HUMAN')">
        {{ choice ? '确认接入' : '暂无在线医生' }}
      </button>
    </div>
    <div v-else-if="modal === 'directory'">
      <p v-for="d in doctors">
        {{ d.name }} · {{ d.department }} · {{ d.title }}<br /><small>{{
          d.specialties?.join(' / ')
        }}</small>
      </p>
      <p v-if="!doctors?.length">暂无在线医生</p>
    </div>
    <form
      class="stack"
      v-else-if="modal === 'recharge' || modal === 'withdraw'"
      @submit.prevent="transfer()"
    >
      <p>当前余额 {{ money(account.balance_cents) }}</p>
      <input placeholder="金额（元）" inputmode="decimal" v-model.trim="amount" required />
      <button class="primary" :disabled="busy">确认{{ dialogTitles[modal] }}</button
      ><button type="button" v-if="modal === 'withdraw'" :disabled="busy" @click="transfer(true)">
        退清全部余额
      </button>
    </form>
  </Modal>
</template>
