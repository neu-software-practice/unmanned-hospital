<script setup>
import { ref, computed, reactive } from 'vue'
import { HeartPulse, LogOut, MessagesSquare, FlaskConical, Pill, ClipboardList } from '@lucide/vue'
import { api, logout } from './auth'
import { busy, error, initial, poll, run } from './requests'
import { queue, states } from './consultation'
import { formatDate, money, splitList } from './formats'
import Modal from './Modal.vue'
import Thread from './Thread.vue'
const me = ref({}),
  rows = ref([]),
  count = ref(0),
  view = ref(),
  record = ref({}),
  history = ref(),
  past = ref()
const drafts = reactive({})
const draft = computed(() => drafts[view.value?.session_id])
const current = computed(() => rows.value.find((r) => r.session_id === view.value?.session_id))
const enabled = computed(
  () =>
    current.value?.fsm_state === 'S_WAIT_DOCTOR' &&
    view.value?.fsm_state === 'S_WAIT_DOCTOR' &&
    !!draft.value &&
    !busy.value,
)
const actions = [
  ['ASK', '发送追问', MessagesSquare],
  ['ADVISE_EXAM', '建议线下检查', FlaskConical],
  ['PRESCRIBE', '选药签发处方', Pill],
  ['ADVICE_ONLY', '仅出居家医嘱', ClipboardList],
]
const path = '/doctor/sessions'
let revision = 0
async function sync() {
  const rev = revision
  const data = await api(path)
  if (rev !== revision) return
  rows.value = queue(data.sessions || [])
  count.value = data.active_count ?? rows.value.length
  if (current.value && current.value.fsm_state !== view.value.fsm_state) await load(current.value, rev)
}
initial(async () => {
  const data = await api('/doctor/me')
  me.value = data.doctor
  await sync()
})
poll(sync)
async function load(r, rev) {
  const data = await api(path + '/' + r.session_id)
  if (rev !== revision) return
  const summary = JSON.parse(data.patient_record_json || '{}') || {}
  record.value = summary
  drafts[r.session_id] ??= {
    kind: '',
    question: '',
    judgment: '',
    exams: '',
    advice: '',
    diagnosis: '',
    basis: '',
    names: '',
    results: null,
    items: [],
  }
  view.value = data
}
function select(r) {
  run(async () => {
    await load(r, ++revision)
  })
}
function status() {
  run(async () => {
    const online_status = me.value.online_status ? 0 : 1
    await api('/doctor/me/status', { online_status }, 'PUT')
    me.value.online_status = online_status
  })
}
function inspect(r) {
  const id = view.value.patient_id
  run(async () => {
    past.value = await api('/doctor/patients/' + id + '/sessions/' + r.session_id)
  })
}
function lookup() {
  run(async () => {
    const names = splitList(draft.value.names)
    if (!names.length || names.length > 20) throw Error('请输入 1 至 20 个药品通用名')
    draft.value.results =
      (await api('/doctor/drugs/specs?names=' + encodeURIComponent(names.join(',')))).drugs || []
  })
}
function decide() {
  run(async () => {
    const d = draft.value,
      id = view.value.session_id
    const body = { action_kind: d.kind }
    if (d.kind === 'ASK') {
      if (!d.question) throw Error('请填写追问内容')
      body.question = d.question
    } else if (d.kind === 'ADVISE_EXAM') {
      const suggested_exams = splitList(d.exams)
      if (!suggested_exams.length) throw Error('请填写建议检查')
      body.exam_advice = { preliminary_judgment: d.judgment, suggested_exams, advice: d.advice }
    } else {
      if (!d.diagnosis || !d.advice) throw Error('请填写诊断和医嘱')
      Object.assign(body, { diagnosis: d.diagnosis, basis: d.basis, advice: d.advice })
      if (d.kind === 'PRESCRIBE') {
        if (!d.items.length) throw Error('请先选择药品')
        body.rx_items = d.items.map(({ drug_id, boxes, dosage, frequency, duration }) => ({
          drug_id,
          boxes,
          dosage,
          frequency,
          duration,
        }))
      }
    }
    ++revision
    const result = await api(path + '/' + id + '/decide', body)
    delete drafts[id]
    const messages = [...(view.value.messages || [])]
    if (result.reply_text) messages.push({ role: 'assistant', content: result.reply_text })
    view.value = { ...view.value, ...result, messages }
    await sync()
  })
}
</script>
<template>
  <header>
    <b class="brand"><HeartPulse /> 医生工作台</b>
    <b>{{ me.name }} · {{ me.department }} {{ me.title }}</b
    ><small>{{ me.specialties?.join(' / ') }}</small>
    <strong>当前在诊 {{ count }} 人</strong>
    <button :disabled="busy" @click="status" :class="{ selected: me.online_status }">
      {{ me.online_status ? '● 在线接诊' : '○ 暂停接诊' }}</button><button
      aria-label="退出登录"
      @click="logout"
    >
      <LogOut />
    </button>
  </header>
  <div class="desk">
    <aside class="panel stack">
      <h2>问诊队列</h2>
      <p v-if="!rows.length">暂无在诊患者</p>
      <button
        v-for="r in rows"
        :key="r.session_id"
        :class="['patient', { selected: r.session_id === view?.session_id }]"
        :disabled="busy"
        @click="select(r)"
      >
        <b>{{ r.patient_id }}</b>
        <strong v-if="r.fsm_state === 'S_WAIT_DOCTOR'" class="red">● 待我回复</strong
        ><small v-else>等病人回复</small>
        <div>{{ r.chief_complaint }}</div>
        <small>{{ r.has_images ? '[图片] ' : '' }}{{ r.last_message }}</small>
      </button>
    </aside>
    <section class="panel">
      <template v-if="view"
        ><div class="row">
          <h2>{{ view.patient_id }} · {{ record.gender }} {{ record.age || '—' }} 岁</h2>
          <button
            @click="
              () => {
                history = true
                past = null
              }
            "
          >
            浏览过往就诊记录
          </button>
        </div>
        <div class="danger">
          ⚠ 过敏史 · {{ record.allergies?.join('、') || '未记录' }}<br />慢病 ·
          {{ record.chronic_diseases?.join('、') || '未记录' }}
        </div>
        <h3>主诉 · {{ view.chief_complaint }}</h3>
        <Thread :view :key="view.session_id"
      /></template>
      <div class="empty" v-else>
        <HeartPulse />
        <h2>选择患者开始接诊</h2>
        待回复的患者会排在队列前方
      </div>
    </section>
    <aside class="panel stack">
      <h2>接诊操作</h2>
      <p v-if="view && !busy && !enabled" role="status">
        {{ view.fsm_state === 'S_WAIT_DOCTOR' ? '已离开接诊队列' : states[view.fsm_state] }}
      </p>
      <button
        v-for="[kind, title, icon] in actions"
        :class="{ selected: draft?.kind === kind }"
        :disabled="!enabled"
        @click="
          () => {
            draft.kind = kind
            error = ''
          }
        "
      >
        <component :is="icon" />{{ title }}
      </button>
      <form v-if="enabled && draft.kind" @submit.prevent="decide" class="stack">
        <textarea
          required
          v-if="draft.kind === 'ASK'"
          placeholder="追问内容"
          v-model.trim="draft.question"
        ></textarea>
        <template v-else>
          <template v-if="draft.kind === 'ADVISE_EXAM'">
            <input required placeholder="初步判断" v-model.trim="draft.judgment" />
            <input required placeholder="检查项目，逗号分隔" v-model.trim="draft.exams" />
          </template>
          <template v-else
            ><input required placeholder="诊断" v-model.trim="draft.diagnosis" /><textarea
              placeholder="诊断依据"
              v-model.trim="draft.basis"
            ></textarea>
          </template>
          <textarea required placeholder="医嘱" v-model.trim="draft.advice"></textarea>
          <template v-if="draft.kind === 'PRESCRIBE'">
            <input
              placeholder="药品通用名，逗号分隔"
              v-model="draft.names"
              @keydown.enter.prevent="lookup" />
            <button type="button" @click="lookup">查询规格与库存</button>
            <small v-if="draft.results?.length === 0">未查到匹配药品</small>
            <button
              type="button"
              v-for="drug in draft.results"
              :disabled="
                !drug.status || !drug.stock || draft.items.some((d) => d.drug_id === drug.drug_id)
              "
              @click="draft.items.push({ ...drug, boxes: 1 })"
            >
              ＋ {{ drug.name }} {{ drug.spec }} · {{ money(drug.unit_price_cents) }} / 盒 ·
              {{ drug.status ? '余 ' + drug.stock + ' 盒' : '停售' }}
            </button>
            <section v-for="(d, i) in draft.items" :key="d.drug_id" class="stack">
              <div class="row">
                {{ d.name }}<button type="button" @click="draft.items.splice(i, 1)">移除</button>
              </div>
              <label
                >盒数<input type="number" min="1" :max="d.stock" required v-model.number="d.boxes"
              /></label>
              <input required placeholder="用量" v-model.trim="d.dosage" /><input
                required
                placeholder="频次"
                v-model.trim="d.frequency"
              /><input required placeholder="疗程" v-model.trim="d.duration" /></section></template
        ></template>
        <button class="primary" :disabled="!enabled">确认提交</button>
      </form>
    </aside>
  </div>
  <Modal
    :busy
    v-model:error="error"
    v-if="history && view"
    title="过往就诊记录"
    @close="history = false"
  >
    <template v-if="past"
      ><button @click="past = null">返回时间轴</button><Thread :view="past"
    /></template>
    <div v-else class="stack">
      <p v-for="e in record.recent_exams">
        {{ e.reported_at }} · {{ e.exam_name }} · {{ e.summary }}
      </p>
      <button v-for="r in record.past_visits" :disabled="busy" @click="inspect(r)">
        {{ formatDate(r.created_at_ms) }} · {{ r.doctor_name }} · {{ r.chief_complaint }}
        {{ r.diagnosis }}
      </button>
      <p v-if="!record.past_visits?.length">暂无过往问诊</p>
    </div></Modal
  >
</template>
