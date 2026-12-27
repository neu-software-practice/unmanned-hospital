include "base.thrift"
include "pharmacy.thrift"
namespace go billing

struct OrderItem {
    1: i64 drug_id
    2: string drug_name
    3: string spec
    4: i32 boxes
    5: i64 unit_price_cents
    6: string dosage
    7: string frequency
    8: string duration
}

struct CreateAndSettleOrderReq {
    1: string prescription_id       // RX_xxx
    2: string session_id            // 线上 SES_xxx 或线下 ENC_xxx（防超时重试双扣）
    3: string patient_id
    4: list<pharmacy.DispenseItem> items
    5: i64 total_amount_cents
    6: optional list<OrderItem> item_details // 与 items 顺序、药品和盒数一致的签发快照
    7: string order_type = ""        // MEDICATION / EXAMINATION / INPATIENT；空按 MEDICATION 处理
    8: string exam_id = ""           // EXAM_xxx
    9: string exam_name = ""         // 检查项目真实名称
    10: bool disable_auto_deduct = false // true=检查单不自动扣预存，留待患者主动支付
    11: string external_ref = ""     // 跨服务总账幂等引用；住院为 STL_xxx
}

struct PayOrderReq {
    1: string order_no
    2: string patient_id
    3: string channel               // "mockpay" / "alipay" / "wxpay"
    4: bool use_balance             // true=优先抵扣预存余额+差额走三方；false=不动预存直接全额三方付
}

struct OrderResp {
    1: base.BaseResp base
    2: string order_no
    3: string prescription_id
    4: string session_id
    5: i64 total_amount_cents
    6: i64 balance_paid_cents
    7: i64 channel_paid_cents
    8: i64 current_balance_cents
    9: string status                // UNPAID / PAYING / PAID / PICKED_UP / DISPENSE_PENDING / REFUNDING / REFUNDED / FAILED / CANCELLED
    10: string channel
    11: string channel_trade_no
    12: string pickup_code
    13: i64 paid_at_ms
    14: string source                // ONLINE / OUTPATIENT
    15: i64 created_at_ms
    16: list<OrderItem> items        // 历史无快照订单只有 drug_id 和 boxes，其他字段为空串或 0
    17: string order_type = ""        // MEDICATION / EXAMINATION / INPATIENT；空按 MEDICATION 处理
    18: string exam_id = ""           // EXAM_xxx
    19: string exam_name = ""         // 检查项目真实名称
    20: string external_ref = ""      // 跨服务总账幂等引用
}

struct OrderSummary {
    1: string order_no
    2: string prescription_id
    3: string session_id
    4: i64 total_amount_cents
    5: i64 balance_paid_cents
    6: i64 channel_paid_cents
    7: string status                // 同 OrderResp.status
    8: string channel
    9: string channel_trade_no
    10: string pickup_code
    11: i64 paid_at_ms
    12: i64 created_at_ms
    13: string source
    14: list<OrderItem> items
    15: i64 current_balance_cents
    16: string order_type = ""        // MEDICATION / EXAMINATION / INPATIENT；空按 MEDICATION 处理
    17: string exam_id = ""           // EXAM_xxx
    18: string exam_name = ""         // 检查项目真实名称
    19: string external_ref = ""      // 跨服务总账幂等引用
}

struct ListOrdersReq {
    1: string patient_id            // 仅由网关注入 JWT sub，不接受客户端指定
    2: i32 limit                    // 0 默认 20；超过 100 按 100 处理
    3: i32 offset                   // 必须 >= 0
    4: string status                // 空=全部；否则为 OrderResp.status 中的状态值
    5: string session_id            // 可选的线上会话或门诊就诊编号
    6: string prescription_id       // 可选的处方编号，与其他条件取交集
    7: string category = ""         // unpaid / paid / pickup / refunded；空=全部，非法值拒绝
}

struct ListOrdersResp {
    1: base.BaseResp base
    2: list<OrderSummary> orders     // 按下单时间倒序、单号倒序
    3: i64 current_balance_cents     // 当前钱包余额，便于一次刷新列表与余额
    4: i64 total                     // 筛选后的总记录数
    5: bool prescription_filter_applied // 仅按处方筛选时为 true；旧服务无此字段，结算任务须等待升级
}

struct CancelOrderReq {
    1: string order_no
    2: string patient_id
}

struct MarkOrderPickedUpReq {
    1: string order_no              // 内部异步同步：药房完成物理发药核销后将总账单置为 PICKED_UP
}

struct GetOrderReq {
    1: string order_no
    2: string patient_id
}

struct RefundOrderReq {
    1: string order_no
    2: string patient_id
    3: string reason
    4: bool exam_refund_authorized = false // 仅网关内部填写，患者不能传入
    5: bool inpatient_refund_authorized = false // 仅住院审批流程内部填写，患者不能传入
}

struct PickupOrderReq {
    1: string order_no
    2: string patient_id
    3: string pickup_code
}

struct LedgerItem {
    1: string ledger_id
    2: string change_type           // RECHARGE / ORDER_PAY / ORDER_PAY_ROLLBACK / ORDER_REFUND / BALANCE_WITHDRAW
    3: i64 delta_cents
    4: i64 balance_after_cents
    5: string related_order_no
    6: string remark
    7: i64 created_at_ms
}

struct GetAccountReq {
    1: string patient_id
    2: i32 ledger_limit
}

struct AccountResp {
    1: base.BaseResp base
    2: string patient_id
    3: i64 balance_cents
    4: bool auto_deduct
    5: list<LedgerItem> recent_ledgers
}

struct RechargeAccountReq {
    1: string patient_id
    2: string request_id
    3: i64 amount_cents
    4: string channel
}

struct WithdrawAccountReq {
    1: string patient_id
    2: string request_id
    3: i64 amount_cents             // 0=一键全部退清；>0 退指定金额
}

struct UpdateAccountSettingsReq {
    1: string patient_id
    2: bool auto_deduct
}

service BillingService {
    OrderResp CreateAndSettleOrder(1: CreateAndSettleOrderReq req)
    OrderResp PayOrder(1: PayOrderReq req)
    OrderResp GetOrder(1: GetOrderReq req)
    ListOrdersResp ListOrders(1: ListOrdersReq req)
    OrderResp RefundOrder(1: RefundOrderReq req)
    OrderResp PickupOrder(1: PickupOrderReq req)
    AccountResp GetAccount(1: GetAccountReq req)
    AccountResp RechargeAccount(1: RechargeAccountReq req)
    AccountResp WithdrawAccount(1: WithdrawAccountReq req)
    AccountResp UpdateAccountSettings(1: UpdateAccountSettingsReq req)
    OrderResp CancelOrder(1: CancelOrderReq req)
    OrderResp MarkOrderPickedUp(1: MarkOrderPickedUpReq req)
}
