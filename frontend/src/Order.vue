<script setup>
import { ref, onMounted } from 'vue'
import { api, busy, poll, report, run } from './app'
import { money } from './core'
import Modal from './Modal.vue'
const props = defineProps(['rx', 'balance'])
const emit = defineEmits(['refresh', 'recharge'])
const order = ref(),
  picked = ref(false),
  confirm = ref(false)
const path = '/billing/orders/' + encodeURIComponent(props.rx.pay_order_no)
const labels = {
  UNPAID: '待支付',
  PAYING: '支付中',
  PAID: '待取药',
  PICKED_UP: '已取药',
  REFUNDED: '已退单',
  DISPENSE_PENDING: '备药中',
  FAILED: '处理失败',
}
let seq = 0
async function sync() {
  const id = ++seq
  const data = await api(path)
  if (seq === id) order.value = data
}
onMounted(() => sync().catch(report))
poll(() => {
  if (['PAYING', 'DISPENSE_PENDING'].includes(order.value?.status)) return sync()
})
function act(action, use_balance) {
  run(async () => {
    ++seq
    const body =
      action === 'pay'
        ? { channel: 'mockpay', use_balance }
        : action === 'pickup'
          ? { pickup_code: order.value.pickup_code }
          : { reason: '患者主动退药' }
    const result = await api(path + '/' + action, body)
    confirm.value = false
    order.value = result.status ? result : null
    if (!order.value) await sync()
    picked.value = action === 'pickup' && order.value.status === 'PICKED_UP'
    emit('refresh')
  })
}
</script>
<template>
  <section class="panel stack">
    <div class="row">
      <b>处方 · {{ rx.diagnosis }}</b
      ><small>{{ rx.pay_order_no }}</small>
    </div>
    <div>{{ rx.basis }}　{{ rx.advice }}</div>
    <div v-for="d in rx.items">
      <b>{{ d.drug_name }} {{ d.spec }} × {{ d.boxes }} 盒</b>　{{ money(d.unit_price_cents) }} /
      盒<br />{{ d.dosage }} {{ d.frequency }} {{ d.duration }}
    </div>
    <div class="row">
      <strong>{{ money(rx.total_amount_cents) }} · {{ labels[order?.status] }}</strong
      ><button :disabled="busy" @click="run(sync)">刷新订单</button>
    </div>
    <template v-if="order">
      <div class="wrap" v-if="order.status === 'UNPAID'">
        <button class="primary" :disabled="busy" @click="act('pay', true)">
          余额抵扣 + 补差价 {{ money(Math.max(0, rx.total_amount_cents - balance)) }}
        </button>
        <button :disabled="busy" @click="act('pay', false)">直接全额付</button>
        <button @click="emit('recharge')">先充值</button>
      </div>
      <template v-else-if="['PAID', 'PICKED_UP', 'REFUNDED'].includes(order.status)">
        <small
          >{{ order.status === 'REFUNDED' ? '已原路退回' : '已支付' }} · 余额
          {{ money(order.balance_paid_cents) }} / 第三方
          {{ money(order.channel_paid_cents) }}</small
        >
        <h2 class="info" v-if="order.status === 'PAID'">取药码 {{ order.pickup_code }}</h2>
        <div class="wrap">
          <button
            class="primary"
            :disabled="busy || order.status !== 'PAID' || !order.pickup_code"
            @click="act('pickup')"
          >
            模拟发药机取药
          </button>
          <button :disabled="busy || order.status !== 'PAID'" @click="confirm = true">
            申请退药退钱
          </button>
        </div>
      </template></template
    >
    <Modal v-if="confirm" title="确认退药退钱" @close="confirm = false"
      ><p>取药码将作废，款项将原路退回。</p>
      <button :disabled="busy" @click="act('refund')">确认退单</button></Modal
    >
    <Modal v-if="picked" title="出药清单" @close="picked = false"
      ><p v-for="d in rx.items">{{ d.drug_name }} {{ d.spec }} × {{ d.boxes }} 盒</p></Modal
    >
  </section>
</template>
