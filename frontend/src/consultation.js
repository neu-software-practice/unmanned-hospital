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
